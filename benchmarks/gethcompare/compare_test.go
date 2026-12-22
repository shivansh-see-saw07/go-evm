package gethcompare

import (
	"bytes"
	"fmt"
	"math/big"
	"testing"

	gethcommon "github.com/ethereum/go-ethereum/common"
	gethstate "github.com/ethereum/go-ethereum/core/state"
	"github.com/ethereum/go-ethereum/core/tracing"
	gethtypes "github.com/ethereum/go-ethereum/core/types"
	gethruntime "github.com/ethereum/go-ethereum/core/vm/runtime"
	"github.com/ethereum/go-ethereum/params"

	"github.com/shivansh-see-saw07/go-evm/internal/blockstm"
	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

const comparisonGasLimit = uint64(1_000_000)

func TestGethKeccakLoopMatchesWithKnownMemoryExpansionGasDelta(t *testing.T) {
	contract := storage.Address{19: 0xCC}
	for _, work := range []int{1, 8, 64, 255} {
		t.Run(fmt.Sprintf("work=%d", work), func(t *testing.T) {
			code := keccakLoopCode(work)
			goState := storage.NewMemoryState()
			if err := goState.SetCode(contract, code); err != nil {
				t.Fatal(err)
			}
			goResult, err := core.RunWithState(code, comparisonGasLimit, goState, contract)
			if err != nil {
				t.Fatalf("go-evm RunWithState: %v", err)
			}

			gethConfig := newGethConfig(t, code, contract)
			gethReturn, gasLeft, err := gethruntime.Call(
				toGethAddress(contract), nil, gethConfig,
			)
			if err != nil {
				t.Fatalf("geth runtime.Call: %v", err)
			}
			gethGasUsed := comparisonGasLimit - gasLeft
			// Geth charges 3 gas to expand fresh call memory to 32 bytes;
			// go-evm currently omits memory-expansion gas.
			if gethGasUsed != goResult.GasUsed+3 {
				t.Errorf("gas used: go-evm=%d geth=%d, want geth to charge 3 more for memory expansion", goResult.GasUsed, gethGasUsed)
			}
			if len(gethReturn) != len(goResult.ReturnData) {
				t.Errorf("return-data lengths: go-evm=%d geth=%d", len(goResult.ReturnData), len(gethReturn))
			}
		})
	}
}

func TestGethAndGoEVMReturnTheSameKeccakDigest(t *testing.T) {
	contract := storage.Address{19: 0xCC}
	code := []byte{
		opcodes.OpPush1, 32,
		opcodes.OpPush1, 0,
		opcodes.OpKeccak256,
		opcodes.OpPush1, 0,
		opcodes.OpMstore,
		opcodes.OpPush1, 32,
		opcodes.OpPush1, 0,
		opcodes.OpReturn,
	}

	goState := storage.NewMemoryState()
	if err := goState.SetCode(contract, code); err != nil {
		t.Fatal(err)
	}
	goResult, err := core.RunWithState(code, comparisonGasLimit, goState, contract)
	if err != nil {
		t.Fatalf("go-evm RunWithState: %v", err)
	}

	gethReturn, _, err := gethruntime.Call(
		toGethAddress(contract), nil, newGethConfig(t, code, contract),
	)
	if err != nil {
		t.Fatalf("geth runtime.Call: %v", err)
	}
	if !bytes.Equal(goResult.ReturnData, gethReturn) {
		t.Errorf("KECCAK digest: go-evm=%x geth=%x", goResult.ReturnData, gethReturn)
	}
}

// BenchmarkKECCAKLoop compares matched direct-call workloads. One operation
// runs txCount calls with the same bytecode, empty input, zero value, address,
// and gas limit in each implementation. This is not a transaction/block-pipeline
// comparison: Geth uses runtime.Call and go-evm uses RunWithState.
func BenchmarkKECCAKLoop(b *testing.B) {
	for _, work := range []int{8, 64} {
		for _, txCount := range []int{64, 1_000, 5_000} {
			for _, mode := range []string{"go-evm-frame", "geth-runtime-call"} {
				name := fmt.Sprintf("work=%03d/calls=%04d/%s", work, txCount, mode)
				b.Run(name, func(b *testing.B) {
					benchmarkKECCAKCalls(b, work, txCount, mode)
				})
			}
		}
	}
}

func benchmarkKECCAKCalls(b *testing.B, work, callCount int, mode string) {
	contract := storage.Address{19: 0xCC}
	code := keccakLoopCode(work)
	goState := storage.NewMemoryState()
	if err := goState.SetCode(contract, code); err != nil {
		b.Fatal(err)
	}
	gethConfig := newGethConfig(b, code, contract)

	var totalGas uint64
	b.ReportAllocs()
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		for callIndex := 0; callIndex < callCount; callIndex++ {
			switch mode {
			case "go-evm-frame":
				result, err := core.RunWithState(code, comparisonGasLimit, goState, contract)
				if err != nil {
					b.Fatalf("go-evm frame %d: %v", callIndex, err)
				}
				totalGas += result.GasUsed
			case "geth-runtime-call":
				_, gasLeft, err := gethruntime.Call(toGethAddress(contract), nil, gethConfig)
				if err != nil {
					b.Fatalf("Geth runtime call %d: %v", callIndex, err)
				}
				totalGas += comparisonGasLimit - gasLeft
			default:
				b.Fatalf("unknown call benchmark mode %q", mode)
			}
		}
	}
	if b.N > 0 {
		blocks := float64(b.N)
		calls := blocks * float64(callCount)
		elapsed := float64(b.Elapsed().Nanoseconds())
		b.ReportMetric(float64(callCount), "calls/block")
		b.ReportMetric(float64(totalGas)/blocks, "gas/block")
		b.ReportMetric(elapsed/blocks, "ns/block")
		b.ReportMetric(elapsed/calls, "ns/call")
	}
}

// BenchmarkGoEVMBlockModes compares go-evm's simplified serial transaction
// path with Block-STM. It intentionally has no Geth result: ProcessTransaction
// omits intrinsic transaction gas and fee processing, so that pipeline would
// not be equivalent to Geth's transaction processor.
func BenchmarkGoEVMBlockModes(b *testing.B) {
	for _, work := range []int{8, 64} {
		for _, txCount := range []int{64, 1_000, 5_000} {
			for _, mode := range []string{"serial-transactions", "blockstm-4-workers", "blockstm-8-workers"} {
				name := fmt.Sprintf("work=%03d/tx=%04d/%s", work, txCount, mode)
				b.Run(name, func(b *testing.B) {
					benchmarkGoEVMBlock(b, work, txCount, mode)
				})
			}
		}
	}
}

func benchmarkGoEVMBlock(b *testing.B, work, txCount int, mode string) {
	contract := storage.Address{19: 0xCC}
	code := keccakLoopCode(work)
	transactions := makeTransactions(txCount, contract)
	goState := storage.NewMemoryState()
	if err := goState.SetCode(contract, code); err != nil {
		b.Fatal(err)
	}

	var totalGas uint64
	b.ReportAllocs()
	b.ReportMetric(float64(txCount), "tx/block")
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		switch mode {
		case "serial-transactions":
			for index, transaction := range transactions {
				result, err := core.ProcessTransaction(goState, transaction)
				if err != nil {
					b.Fatalf("go-evm serial transaction %d: %v", index, err)
				}
				totalGas += result.GasUsed
			}
			advanceNonces(transactions)
		case "blockstm-4-workers", "blockstm-8-workers":
			workers := 4
			if mode == "blockstm-8-workers" {
				workers = 8
			}
			result, err := blockstm.ExecuteBlock(goState, transactions, workers)
			if err != nil {
				b.Fatalf("Block-STM with %d workers: %v", workers, err)
			}
			for _, txResult := range result.Transactions {
				totalGas += txResult.GasUsed
			}
			advanceNonces(transactions)
		default:
			b.Fatalf("unknown go-evm block benchmark mode %q", mode)
		}
	}
	if b.N > 0 {
		blocks := float64(b.N)
		elapsed := float64(b.Elapsed().Nanoseconds())
		b.ReportMetric(float64(totalGas)/blocks, "gas/block")
		b.ReportMetric(elapsed/blocks, "ns/block")
	}
}

func newGethConfig(tb testing.TB, code []byte, contract storage.Address) *gethruntime.Config {
	tb.Helper()
	stateDB, err := gethstate.New(gethtypes.EmptyRootHash, gethstate.NewDatabaseForTesting())
	if err != nil {
		tb.Fatal(err)
	}
	gethContract := toGethAddress(contract)
	stateDB.SetCode(gethContract, code, tracing.CodeChangeUnspecified)
	return &gethruntime.Config{
		ChainConfig: params.AllDevChainProtocolChanges,
		Origin:      gethcommon.Address{19: 0xAA},
		GasLimit:    comparisonGasLimit,
		BlockNumber: big.NewInt(1),
		State:       stateDB,
	}
}

func toGethAddress(address storage.Address) gethcommon.Address {
	return gethcommon.Address(address)
}

func makeTransactions(count int, contract storage.Address) []core.Transaction {
	transactions := make([]core.Transaction, count)
	for index := range transactions {
		target := contract
		transactions[index] = core.Transaction{
			From:     storage.Address{17: 0xA1, 18: byte(index >> 8), 19: byte(index)},
			To:       &target,
			GasLimit: comparisonGasLimit,
		}
	}
	return transactions
}

func advanceNonces(transactions []core.Transaction) {
	for index := range transactions {
		transactions[index].Nonce++
	}
}

func keccakLoopCode(iterations int) []byte {
	if iterations < 1 || iterations > 255 {
		panic("KECCAK loop iterations must be between 1 and 255")
	}
	const loopDestination = byte(2)
	return []byte{
		opcodes.OpPush1, byte(iterations),
		opcodes.OpJumpDest,
		opcodes.OpPush1, 32,
		opcodes.OpPush1, 0,
		opcodes.OpKeccak256,
		opcodes.OpPop,
		opcodes.OpDup1,
		opcodes.OpPush1, 1,
		opcodes.OpSwap1,
		opcodes.OpSub,
		opcodes.OpSwap1,
		opcodes.OpPop,
		opcodes.OpDup1,
		opcodes.OpPush1, loopDestination,
		opcodes.OpJumpi,
		opcodes.OpPop,
	}
}

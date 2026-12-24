package gethcompare

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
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

func TestGethKeccakLoopMatchesMemoryExpansionGas(t *testing.T) {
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
			if gethGasUsed != goResult.GasUsed {
				t.Errorf("gas used: go-evm=%d geth=%d, want equal gas after memory expansion", goResult.GasUsed, gethGasUsed)
			}
			if len(gethReturn) != len(goResult.ReturnData) {
				t.Errorf("return-data lengths: go-evm=%d geth=%d", len(goResult.ReturnData), len(gethReturn))
			}
		})
	}
}

func TestGethMemoryExpansionGasMatches(t *testing.T) {
	contract := storage.Address{19: 0xCC}
	tests := []struct {
		name string
		code []byte
	}{
		{
			name: "MLOAD",
			code: []byte{opcodes.OpPush1, 0, opcodes.OpMload},
		},
		{
			name: "MSTORE",
			code: []byte{opcodes.OpPush1, 1, opcodes.OpPush1, 0, opcodes.OpMstore},
		},
		{
			name: "CALLDATACOPY",
			code: []byte{
				opcodes.OpPush1, 1,
				opcodes.OpPush1, 0,
				opcodes.OpPush1, 0,
				opcodes.OpCallDataCopy,
			},
		},
		{
			name: "RETURN",
			code: []byte{opcodes.OpPush1, 32, opcodes.OpPush1, 0, opcodes.OpReturn},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			goState := storage.NewMemoryState()
			if err := goState.SetCode(contract, test.code); err != nil {
				t.Fatal(err)
			}
			goResult, err := core.RunWithState(test.code, comparisonGasLimit, goState, contract)
			if err != nil {
				t.Fatalf("go-evm RunWithState: %v", err)
			}

			_, gasLeft, err := gethruntime.Call(
				toGethAddress(contract), nil, newGethConfig(t, test.code, contract),
			)
			if err != nil {
				t.Fatalf("geth runtime.Call: %v", err)
			}
			gethGasUsed := comparisonGasLimit - gasLeft
			if goResult.GasUsed != gethGasUsed {
				t.Errorf("gas used: go-evm=%d geth=%d", goResult.GasUsed, gethGasUsed)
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

// BenchmarkGearVersusGethCallBatches runs complete go-evm blocks through the
// retry and predict gear policies and compares them with fixed go-evm modes and
// the closest available Geth baseline: the same number of sequential
// runtime.Call EVM calls. Geth runtime.Call is not a transaction/block processor,
// so this is an EVM-workload comparison that includes go-evm's gear and block
// machinery.
func BenchmarkGearVersusGethCallBatches(b *testing.B) {
	for _, work := range []int{8, 64} {
		for _, txCount := range []int{64, 1_000, 5_000} {
			for _, mode := range []string{"serial-block", "blockstm-4-workers", "auto-retry", "auto-predict", "geth-runtime-call"} {
				name := fmt.Sprintf("work=%03d/tx=%04d/%s", work, txCount, mode)
				b.Run(name, func(b *testing.B) {
					benchmarkGearVersusGethCallBatch(b, work, txCount, mode)
				})
			}
		}
	}
}

type gearDecisionCapture struct {
	enabled bool
	label   string
	modes   []string
	records []map[string]string
}

func (h *gearDecisionCapture) Enabled(context.Context, slog.Level) bool {
	return h.enabled
}

func (h *gearDecisionCapture) Handle(_ context.Context, record slog.Record) error {
	fields := map[string]string{"label": h.label}
	record.Attrs(func(attr slog.Attr) bool {
		fields[attr.Key] = fmt.Sprint(attr.Value.Any())
		if attr.Key == "mode" {
			h.modes = append(h.modes, attr.Value.String())
		}
		return true
	})
	h.records = append(h.records, fields)
	return nil
}

func (h *gearDecisionCapture) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *gearDecisionCapture) WithGroup(string) slog.Handler      { return h }

func benchmarkGearVersusGethCallBatch(b *testing.B, work, txCount int, mode string) {
	contract := storage.Address{19: 0xCC}
	code := keccakLoopCode(work)
	transactions := makeTransactions(txCount, contract)
	goState := storage.NewMemoryState()
	if err := goState.SetCode(contract, code); err != nil {
		b.Fatal(err)
	}
	gethConfig := newGethConfig(b, code, contract)

	frameResult, err := core.RunWithState(code, comparisonGasLimit, goState, contract)
	if err != nil {
		b.Fatalf("go-evm reference frame: %v", err)
	}
	_, gasLeft, err := gethruntime.Call(toGethAddress(contract), nil, gethConfig)
	if err != nil {
		b.Fatalf("Geth reference call: %v", err)
	}
	expectedGasPerCall := frameResult.GasUsed
	if gethGas := comparisonGasLimit - gasLeft; gethGas != expectedGasPerCall {
		b.Fatalf("reference gas mismatch: go-evm=%d Geth=%d", expectedGasPerCall, gethGas)
	}

	var gear *blockstm.GearStick
	var decisions *gearDecisionCapture
	if mode == "auto-retry" || mode == "auto-predict" {
		config := blockstm.DefaultGearConfig()
		if mode == "auto-predict" {
			config.Policy = blockstm.PredictPolicy
		} else {
			config.Policy = blockstm.RetryBasedPolicy
		}
		decisions = &gearDecisionCapture{enabled: true}
		gear, err = blockstm.NewGearStick(config, slog.New(decisions))
		if err != nil {
			b.Fatalf("create gear: %v", err)
		}
	}

	const warmupBlocks = 10
	parallelWarmupBlocks := 0
	for block := 0; block < warmupBlocks; block++ {
		gas, err := runGearVsGethCallBatch(goState, transactions, gethConfig, gear, mode)
		if err != nil {
			b.Fatalf("warm-up block %d: %v", block, err)
		}
		if want := expectedGasPerCall * uint64(txCount); gas != want {
			b.Fatalf("warm-up block %d gas = %d, want %d", block, gas, want)
		}
		if mode != "geth-runtime-call" {
			advanceNonces(transactions)
		}
	}
	if decisions != nil {
		decisions.enabled = false
		for _, selected := range decisions.modes {
			if selected == blockstm.ModeParallel.String() {
				parallelWarmupBlocks++
			}
		}
	}

	b.ReportAllocs()
	b.ReportMetric(float64(txCount), "tx/block")
	b.ResetTimer()
	var totalGas uint64
	for iteration := 0; iteration < b.N; iteration++ {
		gas, err := runGearVsGethCallBatch(goState, transactions, gethConfig, gear, mode)
		if err != nil {
			b.Fatalf("block %d: %v", iteration, err)
		}
		if want := expectedGasPerCall * uint64(txCount); gas != want {
			b.Fatalf("block %d gas = %d, want %d", iteration, gas, want)
		}
		totalGas += gas
		if mode != "geth-runtime-call" {
			advanceNonces(transactions)
		}
	}
	postRunParallel := false
	if mode == "auto-predict" {
		b.StopTimer()
		diagnosePredictReplay(b, work, txCount, b.N, expectedGasPerCall)
		decisions.enabled = true
		firstPostRunDecision := len(decisions.modes)
		gas, err := runGearVsGethCallBatch(goState, transactions, gethConfig, gear, mode)
		decisions.enabled = false
		if err != nil {
			b.Fatalf("post-run predict decision probe: %v", err)
		}
		if want := expectedGasPerCall * uint64(txCount); gas != want {
			b.Fatalf("post-run predict decision probe gas = %d, want %d", gas, want)
		}
		postRunParallel = len(decisions.modes) > firstPostRunDecision &&
			decisions.modes[len(decisions.modes)-1] == blockstm.ModeParallel.String()
	}
	if b.N > 0 {
		blocks := float64(b.N)
		calls := blocks * float64(txCount)
		elapsed := float64(b.Elapsed().Nanoseconds())
		b.ReportMetric(float64(totalGas)/blocks, "gas/block")
		b.ReportMetric(elapsed/blocks, "ns/block")
		b.ReportMetric(elapsed/calls, "ns/tx")
	}
	if mode == "auto-retry" || mode == "auto-predict" {
		b.ReportMetric(float64(parallelWarmupBlocks), "parallel-warmup-blocks")
		b.ReportMetric(float64(warmupBlocks-parallelWarmupBlocks), "serial-warmup-blocks")
		b.ReportMetric(warmupBlocks, "warmup-blocks")
	}
	if mode == "auto-predict" {
		b.ReportMetric(1, "postrun-probe-blocks")
		if postRunParallel {
			b.ReportMetric(1, "postrun-parallel")
		} else {
			b.ReportMetric(0, "postrun-parallel")
		}
	}
}

var predictDiagnosticReplay uint64

func diagnosePredictReplay(b *testing.B, work, txCount, timedBlocks int, expectedGasPerCall uint64) {
	predictDiagnosticReplay++
	replay := predictDiagnosticReplay
	contract := storage.Address{19: 0xCC}
	code := keccakLoopCode(work)
	state := storage.NewMemoryState()
	if err := state.SetCode(contract, code); err != nil {
		b.Fatalf("diagnostic state code: %v", err)
	}
	transactions := makeTransactions(txCount, contract)
	capture := &gearDecisionCapture{enabled: true}
	config := blockstm.DefaultGearConfig()
	config.Policy = blockstm.PredictPolicy
	gear, err := blockstm.NewGearStick(config, slog.New(capture))
	if err != nil {
		b.Fatalf("create diagnostic predict gear: %v", err)
	}

	const warmupBlocks = 10
	totalBlocks := warmupBlocks + timedBlocks
	for block := 0; block < totalBlocks; block++ {
		phase := "warmup"
		phaseBlock := block
		if block >= warmupBlocks {
			phase = "timed-replay"
			phaseBlock = block - warmupBlocks
		}
		capture.label = fmt.Sprintf(
			"predict-diagnostic replay=%d work=%d tx=%d phase=%s block=%d",
			replay, work, txCount, phase, phaseBlock,
		)
		firstRecord := len(capture.records)
		result, err := gear.ExecuteBlock(state, transactions)
		if err != nil {
			b.Fatalf("predict diagnostic %s block %d: %v", phase, phaseBlock, err)
		}
		if gas, want := sumExecutionGas(result.Transactions), expectedGasPerCall*uint64(txCount); gas != want {
			b.Fatalf("predict diagnostic %s block %d gas = %d, want %d", phase, phaseBlock, gas, want)
		}
		if len(capture.records) != firstRecord+1 {
			b.Fatalf("predict diagnostic %s block %d emitted %d decision records, want 1", phase, phaseBlock, len(capture.records)-firstRecord)
		}
		fields := capture.records[firstRecord]
		b.Logf("PREDICT_DIAGNOSTIC %s known_calls=%s unknown_calls=%s work_ns=%s critical_path_ns=%s overhead_ns=%s parallel_estimate_ns=%s mode=%s reason=%s",
			fields["label"], fields["known_calls"], fields["unknown_calls"],
			fields["work_ns"], fields["critical_path_ns"], fields["overhead_ns"],
			fields["parallel_estimate_ns"], fields["mode"], fields["reason"])
		advanceNonces(transactions)
	}
}

func runGearVsGethCallBatch(
	state *storage.MemoryState,
	transactions []core.Transaction,
	gethConfig *gethruntime.Config,
	gear *blockstm.GearStick,
	mode string,
) (uint64, error) {
	switch mode {
	case "serial-block":
		result, err := blockstm.ExecuteBlockWithMode(state, transactions, blockstm.ModeSerial, 0)
		if err != nil {
			return 0, err
		}
		return sumExecutionGas(result.Transactions), nil
	case "blockstm-4-workers":
		result, err := blockstm.ExecuteBlock(state, transactions, 4)
		if err != nil {
			return 0, err
		}
		return sumExecutionGas(result.Transactions), nil
	case "auto-retry", "auto-predict":
		result, err := gear.ExecuteBlock(state, transactions)
		if err != nil {
			return 0, err
		}
		return sumExecutionGas(result.Transactions), nil
	case "geth-runtime-call":
		var total uint64
		for index := range transactions {
			_, gasLeft, err := gethruntime.Call(toGethAddress(*transactions[index].To), nil, gethConfig)
			if err != nil {
				return 0, fmt.Errorf("Geth call %d: %w", index, err)
			}
			total += comparisonGasLimit - gasLeft
		}
		return total, nil
	default:
		return 0, fmt.Errorf("unknown benchmark mode %q", mode)
	}
}

func sumExecutionGas(results []*core.ExecutionResult) uint64 {
	var total uint64
	for _, result := range results {
		if result != nil {
			total += result.GasUsed
		}
	}
	return total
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

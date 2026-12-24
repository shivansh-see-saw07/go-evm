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
	gethvm "github.com/ethereum/go-ethereum/core/vm"
	gethruntime "github.com/ethereum/go-ethereum/core/vm/runtime"
	gethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/holiman/uint256"

	"github.com/shivansh-see-saw07/go-evm/internal/blockstm"
	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

const (
	comparisonGasLimit      = uint64(1_000_000)
	comparisonShanghaiBlock = int64(17_034_870)
	comparisonShanghaiTime  = uint64(1_681_338_455)
)

func TestComparisonForkIsMainnetShanghai(t *testing.T) {
	block := big.NewInt(comparisonShanghaiBlock)
	config := params.MainnetChainConfig
	if !config.IsShanghai(block, comparisonShanghaiTime) {
		t.Fatal("configured comparison block is not Shanghai")
	}
	if config.IsCancun(block, comparisonShanghaiTime) {
		t.Fatal("configured comparison block unexpectedly activates Cancun")
	}
}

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
			gethReturn, gasLeft, err := runGethFrame(gethConfig, code, contract, comparisonGasLimit)
			if err != nil {
				t.Fatalf("geth EVM.Run: %v", err)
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

			gethReturn, gasLeft, err := runGethFrame(
				newGethConfig(t, test.code, contract), test.code, contract, comparisonGasLimit,
			)
			if err != nil {
				t.Fatalf("geth EVM.Run: %v", err)
			}
			gethGasUsed := comparisonGasLimit - gasLeft
			if goResult.GasUsed != gethGasUsed {
				t.Errorf("gas used: go-evm=%d geth=%d", goResult.GasUsed, gethGasUsed)
			}
			if !bytes.Equal(goResult.ReturnData, gethReturn) {
				t.Errorf("return data: go-evm=%x geth=%x", goResult.ReturnData, gethReturn)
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

	gethReturn, gasLeft, err := runGethFrame(
		newGethConfig(t, code, contract), code, contract, comparisonGasLimit,
	)
	if err != nil {
		t.Fatalf("geth EVM.Run: %v", err)
	}
	if !bytes.Equal(goResult.ReturnData, gethReturn) {
		t.Errorf("KECCAK digest: go-evm=%x geth=%x", goResult.ReturnData, gethReturn)
	}
	if gethGasUsed := comparisonGasLimit - gasLeft; goResult.GasUsed != gethGasUsed {
		t.Errorf("gas used: go-evm=%d Geth=%d", goResult.GasUsed, gethGasUsed)
	}
}

func TestPredictSwitchesFromLightToHeavyAgainstShanghai(t *testing.T) {
	const txCount = 64
	contract := storage.Address{19: 0xCC}
	state := storage.NewMemoryState()
	transactions := makeTransactions(txCount, contract)
	decisions := &gearDecisionCapture{enabled: true}
	config := blockstm.DefaultGearConfig()
	config.Policy = blockstm.PredictPolicy
	gear, err := blockstm.NewGearStick(config, slog.New(decisions))
	if err != nil {
		t.Fatal(err)
	}

	workloads := []struct {
		name string
		work int
	}{
		{name: "light", work: 8},
		{name: "heavy", work: 255},
	}
	for _, workload := range workloads {
		code := keccakLoopCode(workload.work)
		if err := state.SetCode(contract, code); err != nil {
			t.Fatalf("set %s contract code: %v", workload.name, err)
		}

		goResult, err := core.RunWithState(code, comparisonGasLimit, state, contract)
		if err != nil {
			t.Fatalf("go-evm %s reference frame: %v", workload.name, err)
		}
		_, gasLeft, err := runGethFrame(
			newGethConfig(t, code, contract), code, contract, comparisonGasLimit,
		)
		if err != nil {
			t.Fatalf("Geth %s reference frame: %v", workload.name, err)
		}
		if gethGas := comparisonGasLimit - gasLeft; goResult.GasUsed != gethGas {
			t.Fatalf("%s reference gas differs: go-evm=%d Geth=%d", workload.name, goResult.GasUsed, gethGas)
		}

		firstDecision := len(decisions.modes)
		for block := 0; block < 10; block++ {
			result, err := gear.ExecuteBlock(state, transactions)
			if err != nil {
				t.Fatalf("%s block %d: %v", workload.name, block, err)
			}
			wantGas := goResult.GasUsed * uint64(txCount)
			if gas := sumExecutionGas(result.Transactions); gas != wantGas {
				t.Fatalf("%s block %d gas = %d, want %d (Geth-matched per-call gas)", workload.name, block, gas, wantGas)
			}
			if len(decisions.modes) == 0 {
				t.Fatalf("%s block %d did not emit a gear decision", workload.name, block)
			}
			mode := decisions.modes[len(decisions.modes)-1]
			decision := decisions.records[len(decisions.records)-1]
			if block < config.PredictMinSlotPhases && mode != blockstm.ModeSerial.String() {
				t.Fatalf("%s untrained block %d selected %s, want serial; decision=%v", workload.name, block, mode, decision)
			}
			if workload.name == "heavy" && block >= config.PredictMinSlotPhases && mode != blockstm.ModeParallel.String() {
				t.Fatalf("trained heavy block %d selected %s, want parallel; decision=%v", block, mode, decision)
			}
			if workload.name == "light" && block >= config.PredictMinSlotPhases {
				clearsMargin := decision["reason"] == "predicted parallel time clears the 10% margin"
				if (mode == blockstm.ModeParallel.String()) != clearsMargin {
					t.Fatalf("trained light block %d selected %s inconsistently with reason %q", block, mode, decision["reason"])
				}
			}
			advanceNonces(transactions)
		}
		t.Logf("predict workload=%s loops=%d modes=%v", workload.name, workload.work, decisions.modes[firstDecision:])
	}
}

func TestGethAndGoEVMFrameFailureConsumesGasAndLeavesStateUntouched(t *testing.T) {
	contract := storage.Address{19: 0xCC}
	code := []byte{opcodes.OpAdd}
	goState := storage.NewMemoryState()
	if err := goState.SetCode(contract, code); err != nil {
		t.Fatal(err)
	}
	goResult, goErr := core.RunWithState(code, comparisonGasLimit, goState, contract)
	if goErr == nil {
		t.Fatal("go-evm frame succeeded with an underflowing ADD")
	}

	gethConfig := newGethConfig(t, code, contract)
	_, gethGasLeft, gethErr := gethruntime.Call(
		toGethAddress(contract), nil, gethConfig,
	)
	if gethErr == nil {
		t.Fatal("Geth call succeeded with an underflowing ADD")
	}
	if goResult.GasUsed != comparisonGasLimit || gethGasLeft != 0 {
		t.Errorf("exceptional gas: go-evm used %d, Geth left %d; want both consume all %d", goResult.GasUsed, gethGasLeft, comparisonGasLimit)
	}

	goCode, err := goState.GetCode(contract)
	if err != nil {
		t.Fatal(err)
	}
	gethCode := gethConfig.State.GetCode(toGethAddress(contract))
	if !bytes.Equal(goCode, gethCode) {
		t.Errorf("contract code changed: go-evm=%x Geth=%x", goCode, gethCode)
	}
	goSlot, err := goState.GetStorage(contract, storage.Word{})
	if err != nil {
		t.Fatal(err)
	}
	gethSlot := gethConfig.State.GetState(toGethAddress(contract), gethcommon.Hash{})
	if !bytes.Equal(goSlot[:], gethSlot[:]) {
		t.Errorf("storage changed: go-evm=%x Geth=%x", goSlot, gethSlot)
	}
}

// BenchmarkKECCAKLoop compares matched EVM-frame workloads. One operation runs
// txCount frames with the same bytecode, empty input, zero value, address, and
// gas limit. State and code are prepared outside the timer. This is not a
// transaction/block-pipeline comparison.
func BenchmarkKECCAKLoop(b *testing.B) {
	for _, work := range []int{8, 64} {
		for _, txCount := range []int{64, 1_000, 5_000} {
			for _, mode := range []string{"go-evm-frame", "geth-evm-run"} {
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
			case "geth-evm-run":
				_, gasLeft, err := runGethFrame(gethConfig, code, contract, comparisonGasLimit)
				if err != nil {
					b.Fatalf("Geth EVM frame %d: %v", callIndex, err)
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

// BenchmarkGearVersusGethCallBatches compares go-evm serial, fixed-parallel,
// and predict-auto block execution against the same number of sequential Geth
// Shanghai EVM.Run frames. Geth is a sequential frame baseline, not a complete
// transaction processor; go-evm block modes include transaction and Block-STM
// machinery.
func BenchmarkGearVersusGethCallBatches(b *testing.B) {
	for _, work := range []int{8, 64} {
		for _, txCount := range []int{64, 1_000, 5_000} {
			for _, mode := range []string{"serial-block", "blockstm-4-workers", "blockstm-8-workers", "auto-predict", "geth-evm-run"} {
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
	_, gasLeft, err := runGethFrame(gethConfig, code, contract, comparisonGasLimit)
	if err != nil {
		b.Fatalf("Geth reference frame: %v", err)
	}
	expectedGasPerCall := frameResult.GasUsed
	if gethGas := comparisonGasLimit - gasLeft; gethGas != expectedGasPerCall {
		b.Fatalf("reference gas mismatch: go-evm=%d Geth=%d", expectedGasPerCall, gethGas)
	}

	var gear *blockstm.GearStick
	var decisions *gearDecisionCapture
	if mode == "auto-predict" {
		config := blockstm.DefaultGearConfig()
		config.Policy = blockstm.PredictPolicy
		decisions = &gearDecisionCapture{enabled: true}
		gear, err = blockstm.NewGearStick(config, slog.New(decisions))
		if err != nil {
			b.Fatalf("create gear: %v", err)
		}
	}

	const warmupBlocks = 10
	parallelWarmupBlocks := 0
	for block := 0; block < warmupBlocks; block++ {
		gas, err := runGearVsGethCallBatch(goState, transactions, code, gethConfig, gear, mode)
		if err != nil {
			b.Fatalf("warm-up block %d: %v", block, err)
		}
		if want := expectedGasPerCall * uint64(txCount); gas != want {
			b.Fatalf("warm-up block %d gas = %d, want %d", block, gas, want)
		}
		if mode != "geth-evm-run" {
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
		gas, err := runGearVsGethCallBatch(goState, transactions, code, gethConfig, gear, mode)
		if err != nil {
			b.Fatalf("block %d: %v", iteration, err)
		}
		if want := expectedGasPerCall * uint64(txCount); gas != want {
			b.Fatalf("block %d gas = %d, want %d", iteration, gas, want)
		}
		totalGas += gas
		if mode != "geth-evm-run" {
			advanceNonces(transactions)
		}
	}
	postRunParallel := false
	if mode == "auto-predict" {
		b.StopTimer()
		diagnosePredictReplay(b, work, txCount, b.N, expectedGasPerCall)
		decisions.enabled = true
		firstPostRunDecision := len(decisions.modes)
		gas, err := runGearVsGethCallBatch(goState, transactions, code, gethConfig, gear, mode)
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
	code []byte,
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
	case "blockstm-8-workers":
		result, err := blockstm.ExecuteBlock(state, transactions, 8)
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
	case "geth-evm-run":
		var total uint64
		for index := range transactions {
			_, gasLeft, err := runGethFrame(
				gethConfig, code, *transactions[index].To, comparisonGasLimit,
			)
			if err != nil {
				return 0, fmt.Errorf("Geth frame %d: %w", index, err)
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
		ChainConfig: params.MainnetChainConfig,
		Origin:      gethcommon.Address{19: 0xAA},
		GasLimit:    comparisonGasLimit,
		BlockNumber: big.NewInt(comparisonShanghaiBlock),
		Time:        comparisonShanghaiTime,
		Difficulty:  new(big.Int),
		GasPrice:    new(big.Int),
		BaseFee:     new(big.Int),
		Random:      new(gethcommon.Hash),
		State:       stateDB,
	}
}

func runGethFrame(config *gethruntime.Config, code []byte, address storage.Address, gasLimit uint64) ([]byte, uint64, error) {
	evm := gethruntime.NewEnv(config)
	contract := gethvm.NewContract(
		gethcommon.Address{}, toGethAddress(address), new(uint256.Int), gasLimit, nil,
	)
	contract.SetCallCode(gethcrypto.Keccak256Hash(code), code)
	output, err := evm.Run(contract, nil, false)
	return output, contract.Gas, err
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

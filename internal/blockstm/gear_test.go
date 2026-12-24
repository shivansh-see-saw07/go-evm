package blockstm

import (
	"math"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestSelectMode(t *testing.T) {
	config := GearConfig{
		Workers:                4,
		MinTransactions:        2,
		MinExpectedWork:        100,
		SerialRetryThreshold:   0.30,
		ParallelRetryThreshold: 0.10,
		ProbeInterval:          3,
	}
	tests := []struct {
		name  string
		stats SelectorStats
		mode  ExecutionMode
	}{
		{
			name:  "first block starts serial",
			stats: SelectorStats{TransactionCount: 8, ExpectedWork: 1_000, BlocksSinceParallel: 3},
			mode:  ModeSerial,
		},
		{
			name:  "block size is checked before retry verdict",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 1, ExpectedWork: 1_000, RetryVerdict: RetryPreferParallel, BlocksSinceParallel: 3},
			mode:  ModeSerial,
		},
		{
			name:  "work is checked before low retry verdict",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 8, ExpectedWork: 99, RetryVerdict: RetryPreferParallel, BlocksSinceParallel: 3},
			mode:  ModeSerial,
		},
		{
			name:  "parallel verdict selects parallel when work is sufficient",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 8, ExpectedWork: 100, RetryVerdict: RetryPreferParallel},
			mode:  ModeParallel,
		},
		{
			name:  "serial verdict holds before probe interval",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 8, ExpectedWork: 100, RetryVerdict: RetryPreferSerial, BlocksSinceParallel: 2},
			mode:  ModeSerial,
		},
		{
			name:  "serial verdict probes at interval",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 8, ExpectedWork: 100, RetryVerdict: RetryPreferSerial, BlocksSinceParallel: 3},
			mode:  ModeParallel,
		},
		{
			name:  "unknown verdict uses an initial parallel probe",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 8, ExpectedWork: 100, BlocksSinceParallel: 1},
			mode:  ModeParallel,
		},
		{
			name:  "unknown verdict after a middling sample defaults to serial",
			stats: SelectorStats{HasPriorBlock: true, HasParallelSample: true, TransactionCount: 8, ExpectedWork: 100, BlocksSinceParallel: 1},
			mode:  ModeSerial,
		},
		{
			name:  "retry rate may exceed one hundred percent",
			stats: SelectorStats{HasPriorBlock: true, TransactionCount: 8, ExpectedWork: 100, RetryVerdict: RetryPreferSerial},
			mode:  ModeSerial,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, _ := SelectMode(test.stats, config)
			if got != test.mode {
				t.Fatalf("SelectMode() = %s, want %s", got, test.mode)
			}
		})
	}
}

func TestDefaultGearPolicyIsPredictAndOtherPoliciesRemainSelectable(t *testing.T) {
	if config := DefaultGearConfig(); config.Policy != PredictPolicy {
		t.Fatalf("default policy = %v, want predict", config.Policy)
	}

	for _, policy := range []GearPolicy{RetryBasedPolicy, TimingBasedPolicy, PredictPolicy} {
		config := DefaultGearConfig()
		config.Policy = policy
		gear, err := NewGearStick(config, nil)
		if err != nil {
			t.Fatalf("create gear with policy %v: %v", policy, err)
		}
		if gear.config.Policy != policy {
			t.Fatalf("created gear policy = %v, want %v", gear.config.Policy, policy)
		}
	}
}

func TestSelectTimingModeUsesTenPercentMarginAndExponentialProbe(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = TimingBasedPolicy
	config.ProbeInterval = 8
	config.MaxProbeInterval = 512
	config.ProbeBackoff = ExponentialProbeBackoff
	base := SelectorStats{
		HasPriorBlock:         true,
		TransactionCount:      8,
		SerialNSPerGas:        10,
		ParallelNSPerGas:      9,
		SerialTimingSamples:   1,
		ParallelTimingSamples: 1,

		CurrentProbeInterval: 8,
	}
	if mode, _ := SelectMode(base, config); mode != ModeParallel {
		t.Fatalf("parallel at exactly 10%% faster selected %s, want parallel", mode)
	}
	base.ParallelNSPerGas = 9.1
	if mode, _ := SelectMode(base, config); mode != ModeSerial {
		t.Fatalf("parallel less than 10%% faster selected %s, want serial", mode)
	}
	base.ParallelNSPerGas = 8.9
	if mode, _ := SelectMode(base, config); mode != ModeParallel {
		t.Fatalf("parallel at 11%% faster selected %s, want parallel", mode)
	}
	base.BlocksSinceTimingProbe = 8
	if mode, _ := SelectMode(base, config); mode != ModeSerial {
		t.Fatalf("periodic probe selected %s, want serial probe of the preferred parallel mode", mode)
	}
	base.ParallelNSPerGas = 10
	if mode, _ := SelectMode(base, config); mode != ModeParallel {
		t.Fatalf("periodic probe selected %s, want parallel probe of the preferred serial mode", mode)
	}
}

func TestTimingHistoryAccountsForTransactionsWithoutExecutionGas(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = TimingBasedPolicy
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := &BlockResult{Transactions: []*core.ExecutionResult{{GasUsed: 0}}}
	gear.updateTimingHistory(ModeSerial, result, 21_000)
	if gear.serialTimingSamples != 1 || gear.serialNSPerGas != 1 {
		t.Fatalf("timing sample for an empty-code transaction = samples:%d ns/gas:%f, want 1/1", gear.serialTimingSamples, gear.serialNSPerGas)
	}
}

func TestTimingHistoryUpdatesAveragesAndProbeBackoff(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = TimingBasedPolicy
	config.ProbeInterval = 8
	config.MaxProbeInterval = 32
	config.ProbeBackoff = ExponentialProbeBackoff
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	result := &BlockResult{Transactions: []*core.ExecutionResult{{GasUsed: 100}}}
	gear.updateTimingHistory(ModeSerial, result, 1000)
	gear.updateTimingHistory(ModeParallel, result, 1000)
	gear.blocksSinceTimingProbe = 8
	gear.updateTimingHistory(ModeParallel, result, 1000)
	if gear.currentProbeInterval != 16 || gear.timingPreferredMode != ModeSerial {
		t.Fatalf("failed parallel probe: interval=%d preferred=%s, want 16/serial", gear.currentProbeInterval, gear.timingPreferredMode)
	}
	gear.blocksSinceTimingProbe = 16
	gear.updateTimingHistory(ModeParallel, result, 500)
	if gear.currentProbeInterval != 8 || gear.timingPreferredMode != ModeParallel {
		t.Fatalf("successful parallel probe: interval=%d preferred=%s, want 8/parallel", gear.currentProbeInterval, gear.timingPreferredMode)
	}
}

func TestRetryVerdictUsesHysteresisAndAllowsRatesOverOne(t *testing.T) {
	config := GearConfig{
		Workers:                1,
		MinTransactions:        1,
		MinExpectedWork:        0,
		SerialRetryThreshold:   0.30,
		ParallelRetryThreshold: 0.10,
		ProbeInterval:          1,
		MaxTargetSamples:       8,
	}
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	gear.retryVerdict = RetryPreferParallel
	transactions := make([]core.Transaction, 10)
	gear.updateHistory(ModeParallel, transactions, &BlockResult{Reexecutions: []uint64{1}})
	if gear.retryVerdict != RetryPreferParallel {
		t.Fatalf("10%% retry rate changed verdict to %v; exact threshold should preserve it", gear.retryVerdict)
	}
	gear.updateHistory(ModeParallel, []core.Transaction{{}, {}}, &BlockResult{Reexecutions: []uint64{3, 0}})
	if gear.retryVerdict != RetryPreferSerial {
		t.Fatalf("150%% retry rate verdict = %v, want serial", gear.retryVerdict)
	}
}

func TestExponentialProbeBackoffGrowsAndResets(t *testing.T) {
	config := GearConfig{
		Workers:                4,
		MinTransactions:        2,
		MinExpectedWork:        50_000,
		SerialRetryThreshold:   0.30,
		ParallelRetryThreshold: 0.10,
		ProbeInterval:          8,
		MaxProbeInterval:       512,
		ProbeBackoff:           ExponentialProbeBackoff,
		MaxTargetSamples:       16,
	}
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	transactions := []core.Transaction{{}}
	record := func(retries uint64) {
		gear.updateHistory(ModeParallel, transactions, &BlockResult{Reexecutions: []uint64{retries}})
	}

	record(1)
	if gear.retryVerdict != RetryPreferSerial || gear.currentProbeInterval != 8 {
		t.Fatalf("initial high-retry probe: verdict=%v interval=%d, want serial/8", gear.retryVerdict, gear.currentProbeInterval)
	}

	for wantInterval := 16; wantInterval <= config.MaxProbeInterval; wantInterval *= 2 {
		gear.blocksSinceParallel = gear.currentProbeInterval
		mode, _ := SelectMode(SelectorStats{
			HasPriorBlock:        true,
			TransactionCount:     8,
			ExpectedWork:         100_000,
			RetryVerdict:         gear.retryVerdict,
			BlocksSinceParallel:  gear.blocksSinceParallel,
			CurrentProbeInterval: gear.currentProbeInterval,
		}, config)
		if mode != ModeParallel {
			t.Fatalf("probe at interval %d selected %s", gear.currentProbeInterval, mode)
		}
		record(1)
		wantInterval = min(wantInterval, config.MaxProbeInterval)
		if gear.currentProbeInterval != wantInterval {
			t.Fatalf("backoff interval = %d, want %d", gear.currentProbeInterval, wantInterval)
		}
		if wantInterval == config.MaxProbeInterval {
			break
		}
	}

	gear.blocksSinceParallel = gear.currentProbeInterval
	record(0)
	if gear.retryVerdict != RetryPreferParallel || gear.currentProbeInterval != config.ProbeInterval {
		t.Fatalf("successful probe did not reset backoff: verdict=%v interval=%d", gear.retryVerdict, gear.currentProbeInterval)
	}
}

func TestNearThresholdWorkloadCrossesTheDefaultParallelGate(t *testing.T) {
	workload := makeGearWorkload("heavy", 3, 2)
	workload.code = keccakLoopCode(214)
	state := storage.NewMemoryState()
	if err := state.SetCode(workload.contract, workload.code); err != nil {
		t.Fatal(err)
	}
	for _, block := range workload.blocks {
		for _, tx := range block {
			if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
				t.Fatal(err)
			}
		}
	}
	config := DefaultGearConfig()
	config.Policy = RetryBasedPolicy
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gear.ExecuteBlock(state, workload.blocks[0]); err != nil {
		t.Fatalf("serial baseline block: %v", err)
	}
	gotWork := estimateExpectedWork(workload.blocks[1], gear.averageGasPerTx, gear.gasByTarget)
	if gotWork < 50_000 || gotWork > 51_000 {
		t.Fatalf("estimated near-threshold block work = %d, want 50,000..51,000", gotWork)
	}
	if _, err := gear.ExecuteBlock(state, workload.blocks[1]); err != nil {
		t.Fatalf("near-threshold block: %v", err)
	}
	if gear.parallelBlocks != 1 {
		t.Fatalf("parallel blocks = %d, want selector to admit a just-over-threshold block", gear.parallelBlocks)
	}
}

func TestEstimateExpectedWorkUsesRecentGasAndCurrentLimits(t *testing.T) {
	transactions := []core.Transaction{{GasLimit: 50}, {GasLimit: 200}, {GasLimit: 0}}
	if got, want := estimateExpectedWork(transactions, 100, nil), uint64(150); got != want {
		t.Fatalf("estimateExpectedWork() = %d, want %d", got, want)
	}
	if got := estimateExpectedWork([]core.Transaction{{GasLimit: math.MaxUint64}, {GasLimit: 1}}, math.MaxUint64, nil); got != math.MaxUint64 {
		t.Fatalf("overflowing work estimate = %d, want saturation at MaxUint64", got)
	}
}

func TestGasSamplesAreDestinationSpecificAndBounded(t *testing.T) {
	config := GearConfig{
		Workers:                1,
		MinTransactions:        1,
		MinExpectedWork:        0,
		SerialRetryThreshold:   0.30,
		ParallelRetryThreshold: 0.10,
		ProbeInterval:          2,
		MaxTargetSamples:       2,
	}
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	first := storage.Address{19: 1}
	second := storage.Address{19: 2}
	third := storage.Address{19: 3}
	gear.rememberTargetGas(first, 100)
	gear.rememberTargetGas(second, 0)
	gear.rememberTargetGas(third, 50)
	if len(gear.gasByTarget) != config.MaxTargetSamples {
		t.Fatalf("cached %d targets, want configured maximum %d", len(gear.gasByTarget), config.MaxTargetSamples)
	}
	if _, retained := gear.gasByTarget[first]; retained {
		t.Fatal("oldest target sample was not evicted")
	}
	if gear.positiveGasSamples != 1 {
		t.Fatalf("positive sample count = %d, want 1", gear.positiveGasSamples)
	}

	transactions := []core.Transaction{{To: &second, GasLimit: 1_000}, {To: &third, GasLimit: 25}}
	if got, want := estimateExpectedWork(transactions, 300, gear.gasByTarget), uint64(25); got != want {
		t.Fatalf("destination-specific expected work = %d, want %d", got, want)
	}
}

func TestExecuteSerialBlockFailureDoesNotCommitEarlierTransactions(t *testing.T) {
	state := storage.NewMemoryState()
	sender := storage.Address{19: 41}
	firstRecipient := storage.Address{19: 42}
	secondRecipient := storage.Address{19: 43}
	if err := state.SetBalance(sender, storage.Word{31: 50}); err != nil {
		t.Fatal(err)
	}

	_, err := ExecuteBlockWithMode(state, []core.Transaction{
		{From: sender, To: &firstRecipient, Nonce: 0, Value: storage.Word{31: 5}, GasLimit: 30_000},
		{From: sender, To: &secondRecipient, Nonce: 2, Value: storage.Word{31: 7}, GasLimit: 30_000},
	}, ModeSerial, 0)
	if err == nil {
		t.Fatal("serial mode succeeded with a later invalid sender nonce")
	}
	assertBalance(t, state, sender, 50)
	assertBalance(t, state, firstRecipient, 0)
	assertBalance(t, state, secondRecipient, 0)
	assertNonce(t, state, sender, 0)
}

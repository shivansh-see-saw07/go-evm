package blockstm

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/shivansh-see-saw07/go-evm/internal/analyzer"
	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestSelectPredictMode(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.Workers = 4
	config.MinTransactions = 2
	config.PredictOverheadPerTx = 10

	tests := []struct {
		name       string
		stats      PredictStats
		mode       ExecutionMode
		serialNS   uint64
		parallelNS uint64
		overhead   time.Duration
	}{
		{
			name:     "empty block stays serial",
			stats:    PredictStats{},
			mode:     ModeSerial,
			serialNS: 0,
		},
		{
			name:       "unknown calls count as serial",
			stats:      PredictStats{TransactionCount: 8, Workers: 4, WorkNS: 8_000, CriticalPathNS: 1_000, UnknownCalls: 1},
			mode:       ModeSerial,
			serialNS:   8_000,
			parallelNS: 0,
		},
		{
			name:       "plain transfers have no predicted EVM work",
			stats:      PredictStats{TransactionCount: 8, Workers: 4},
			mode:       ModeSerial,
			serialNS:   0,
			parallelNS: 0,
		},
		{
			name:       "independent known work clears ten percent margin",
			stats:      PredictStats{TransactionCount: 8, Workers: 4, WorkNS: 8_000, CriticalPathNS: 1_000},
			mode:       ModeParallel,
			serialNS:   8_000,
			parallelNS: 2_080,
		},
		{
			name:       "critical path can prevent parallelism",
			stats:      PredictStats{TransactionCount: 8, Workers: 4, WorkNS: 8_000, CriticalPathNS: 7_950},
			mode:       ModeSerial,
			serialNS:   8_000,
			parallelNS: 8_030,
		},
		{
			name:       "overhead can erase parallel benefit",
			stats:      PredictStats{TransactionCount: 8, Workers: 4, WorkNS: 8_000, CriticalPathNS: 1_000},
			mode:       ModeSerial,
			serialNS:   8_000,
			parallelNS: 7_208,
			overhead:   651,
		},
		{
			name:     "fewer than minimum transactions stays serial",
			stats:    PredictStats{TransactionCount: 1, Workers: 4, WorkNS: 8_000, CriticalPathNS: 1_000},
			mode:     ModeSerial,
			serialNS: 8_000,
		},
		{
			name:     "one worker stays serial",
			stats:    PredictStats{TransactionCount: 8, Workers: 1, WorkNS: 8_000, CriticalPathNS: 1_000},
			mode:     ModeSerial,
			serialNS: 8_000,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			testConfig := config
			if test.overhead > 0 {
				testConfig.PredictOverheadPerTx = test.overhead
			}
			mode, _, estimate := SelectPredictMode(test.stats, testConfig)
			if mode != test.mode {
				t.Fatalf("mode = %s, want %s", mode, test.mode)
			}
			if estimate.SerialNS != test.serialNS || estimate.ParallelNS != test.parallelNS {
				t.Fatalf("estimate = %+v, want serial=%d parallel=%d", estimate, test.serialNS, test.parallelNS)
			}
		})
	}
}

func TestCriticalPathCanBeSkippedWhenOverheadPrecludesParallel(t *testing.T) {
	config := DefaultGearConfig()
	config.Workers = 4
	config.MinTransactions = 2
	config.PredictOverheadPerTx = 20_000

	lowWork := PredictStats{TransactionCount: 64, Workers: 4, WorkNS: 100_000}
	if criticalPathCanChangeDecision(lowWork, config) {
		t.Fatal("critical path cannot overcome per-transaction overhead for this block")
	}
	mode, _, _ := SelectPredictMode(lowWork, config)
	if mode != ModeSerial {
		t.Fatalf("mode with omitted critical path = %s, want serial", mode)
	}

	heavyWork := lowWork
	heavyWork.WorkNS = 10_000_000
	if !criticalPathCanChangeDecision(heavyWork, config) {
		t.Fatal("critical path could still affect a viable parallel decision")
	}
}

func TestPredictHeavyBlocksBecomeKnownAfterSixPhases(t *testing.T) {
	for _, txCount := range []int{64, 1_000, 5_000} {
		t.Run(fmt.Sprintf("tx=%d", txCount), func(t *testing.T) {
			config := DefaultGearConfig()
			config.Policy = PredictPolicy
			gear, err := NewGearStick(config, nil)
			if err != nil {
				t.Fatal(err)
			}

			contract := storage.Address{19: 0xCC}
			code := predictKeccakLoopCode(64)
			state := storage.NewMemoryState()
			if err := state.SetCode(contract, code); err != nil {
				t.Fatal(err)
			}
			transactions := makePredictBenchmarkTransactions(txCount, contract)

			for block := 0; block < 10; block++ {
				_, stats, err := gear.planPredictBlock(state, transactions)
				if err != nil {
					t.Fatalf("plan block %d: %v", block, err)
				}
				mode, reason, estimate := SelectPredictMode(stats, gear.config)
				overhead := saturatingMultiply(uint64(txCount), uint64(config.PredictOverheadPerTx))
				t.Logf("block=%d known_calls=%d unknown_calls=%d work_ns=%d critical_path_ns=%d overhead_ns=%d parallel_estimate_ns=%d mode=%s reason=%s",
					block, stats.TransactionCount-stats.UnknownCalls, stats.UnknownCalls,
					estimate.SerialNS, stats.CriticalPathNS, overhead, estimate.ParallelNS, mode, reason)

				if block < config.PredictMinSlotPhases {
					if mode != ModeSerial || stats.UnknownCalls != txCount {
						t.Fatalf("before six phases: mode=%s unknown=%d, want serial and %d unknown calls", mode, stats.UnknownCalls, txCount)
					}
				} else if mode != ModeParallel || stats.UnknownCalls != 0 {
					t.Fatalf("after six phases: mode=%s reason=%s known=%d unknown=%d work=%d critical_path=%d overhead=%d parallel_estimate=%d; want parallel with all calls known",
						mode, reason, stats.TransactionCount-stats.UnknownCalls, stats.UnknownCalls,
						estimate.SerialNS, stats.CriticalPathNS, overhead, estimate.ParallelNS)
				}

				if _, err := gear.ExecuteBlock(state, transactions); err != nil {
					t.Fatalf("execute block %d: %v", block, err)
				}
				advancePredictBenchmarkNonces(transactions)
			}
		})
	}
}

func predictKeccakLoopCode(iterations int) []byte {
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

func makePredictBenchmarkTransactions(count int, contract storage.Address) []core.Transaction {
	transactions := make([]core.Transaction, count)
	for index := range transactions {
		target := contract
		transactions[index] = core.Transaction{
			From:     storage.Address{17: 0xA1, 18: byte(index >> 8), 19: byte(index)},
			To:       &target,
			GasLimit: 1_000_000,
		}
	}
	return transactions
}

func advancePredictBenchmarkNonces(transactions []core.Transaction) {
	for index := range transactions {
		transactions[index].Nonce++
	}
}

func TestPredictPolicyLearnsSerialCallThenSelectsParallel(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.MinTransactions = 2
	config.PredictOverheadPerTx = 0
	config.PredictSampleInterval = 1
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}

	state := storage.NewMemoryState()
	contract := storage.Address{19: 99}
	code := []byte{opcodes.OpPush1, 1, opcodes.OpPop}
	if err := state.SetCode(contract, code); err != nil {
		t.Fatal(err)
	}
	first := makePredictTransactions(8, contract, 0)
	firstResult, err := gear.ExecuteBlock(state, first)
	if err != nil {
		t.Fatalf("initial serial training block: %v", err)
	}
	if len(firstResult.Transactions) != len(first) || gear.parallelBlocks != 0 {
		t.Fatalf("first block did not train serially: txs=%d parallel_blocks=%d", len(firstResult.Transactions), gear.parallelBlocks)
	}
	if len(gear.predictions) != 1 {
		t.Fatalf("prediction cache size = %d, want 1", len(gear.predictions))
	}
	for key, entry := range gear.predictions {
		if key.codeHash != storage.CodeHash(code) || entry.samples != uint64(len(first)) || entry.calls != uint64(len(first)) || entry.averageNS == 0 {
			t.Fatalf("cache entry not trained: key=%x entry=%+v", key.codeHash, entry)
		}
	}

	second := makePredictTransactions(8, contract, 1)
	plans, _, err := gear.planPredictBlock(state, second)
	if err != nil {
		t.Fatal(err)
	}
	profileCount := 0
	for _, plan := range plans {
		if plan.profile {
			profileCount++
		}
		if plan.trackAccess != plan.profile {
			t.Fatalf("production sampling must time and track together: profile=%t track=%t", plan.profile, plan.trackAccess)
		}
	}
	if profileCount != len(second) {
		t.Fatalf("known call profile count = %d, want all calls at interval 1", profileCount)
	}
	if _, err := gear.ExecuteBlock(state, second); err != nil {
		t.Fatalf("known parallel block: %v", err)
	}
	if gear.parallelBlocks != 1 {
		t.Fatalf("parallel blocks = %d, want 1 after learned independent workload", gear.parallelBlocks)
	}
}

func TestPredictPolicyParallelMatchesSerialAfterTraining(t *testing.T) {
	workload := makeGearWorkload("heavy", 8, 2)
	serialState := storage.NewMemoryState()
	predictState := storage.NewMemoryState()
	for _, state := range []*storage.MemoryState{serialState, predictState} {
		if err := state.SetCode(workload.contract, workload.code); err != nil {
			t.Fatal(err)
		}
		for _, block := range workload.blocks {
			for _, transaction := range block {
				if err := state.SetBalance(transaction.From, storage.Word{31: 2}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.PredictSampleInterval = 1
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	addresses := []storage.Address{workload.contract}
	for blockIndex, block := range workload.blocks {
		serialResult, err := ExecuteBlockWithMode(serialState, block, ModeSerial, 0)
		if err != nil {
			t.Fatalf("serial block %d: %v", blockIndex, err)
		}
		predictResult, err := gear.ExecuteBlock(predictState, block)
		if err != nil {
			t.Fatalf("predict block %d: %v", blockIndex, err)
		}
		if !reflect.DeepEqual(predictResult.Transactions, serialResult.Transactions) {
			t.Fatalf("transaction results differ on block %d", blockIndex)
		}
		if blockIndex == 0 && gear.parallelBlocks != 0 {
			t.Fatal("cold prediction block should execute serially")
		}
		if blockIndex == 1 && gear.parallelBlocks != 1 {
			t.Fatal("trained independent block should execute in parallel")
		}
		for _, transaction := range block {
			addresses = append(addresses, transaction.From)
		}
	}
	assertDifferentialStateEqual(t, serialState, predictState, addresses, nil)
}

func TestPredictStorageSlotsEstimateLongestObservedChain(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.PredictOverheadPerTx = 0
	config.PredictSampleInterval = 1
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := storage.NewMemoryState()
	contract := storage.Address{19: 88}
	if err := state.SetCode(contract, runtimeStorageUpdateCode()); err != nil {
		t.Fatal(err)
	}
	training := makeSlotTransactions(contract, []byte{1, 1, 2, 3}, 0)
	if _, err := gear.ExecuteBlock(state, training); err != nil {
		t.Fatalf("serial training block: %v", err)
	}
	if len(gear.predictions) != 1 {
		t.Fatalf("prediction entries = %d, want 1", len(gear.predictions))
	}
	for _, entry := range gear.predictions {
		if entry.slotSamples != 4 || entry.slotCounts[storage.Word{31: 1}] != 2 {
			t.Fatalf("slot frequency model = samples:%d counts:%v, want 4 samples and slot 1 twice", entry.slotSamples, entry.slotCounts)
		}
		predicted := makeSlotTransactions(contract, []byte{1, 2, 2, 3}, 1)
		_, stats, err := gear.planPredictBlock(state, predicted)
		if err != nil {
			t.Fatal(err)
		}
		wantChain := entry.averageNS * 2
		if stats.CriticalPathNS != wantChain {
			t.Fatalf("predicted critical path = %d ns, want %d ns from most frequent slot", stats.CriticalPathNS, wantChain)
		}
	}
}

func TestPredictSampleIntervalControlsWarmSampleRate(t *testing.T) {
	contract := storage.Address{19: 76}
	code := []byte{opcodes.OpPush1, 1, opcodes.OpPop}
	transactions := makePredictTransactions(64, contract, 0)
	for _, test := range []struct {
		interval int
		want     int
	}{{1, 64}, {4, 16}, {8, 8}, {16, 4}, {32, 2}, {64, 1}} {
		t.Run(fmt.Sprintf("interval=%d", test.interval), func(t *testing.T) {
			config := DefaultGearConfig()
			config.Policy = PredictPolicy
			config.PredictSampleInterval = test.interval
			gear, err := NewGearStick(config, nil)
			if err != nil {
				t.Fatal(err)
			}
			state := storage.NewMemoryState()
			if err := state.SetCode(contract, code); err != nil {
				t.Fatal(err)
			}
			key := predictionKey{codeHash: storage.CodeHash(code)}
			entry := gear.insertPrediction(key)
			entry.averageNS = 1_000
			entry.samples = 1
			entry.calls = 64
			entry.slotSamples = 1
			entry.slotCounts = map[storage.Word]uint64{{31: 1}: 1}
			entry.slotsComplete = true

			plans, _, err := gear.planPredictBlock(state, transactions)
			if err != nil {
				t.Fatal(err)
			}
			sampled := 0
			for _, plan := range plans {
				if plan.profile {
					sampled++
				}
				if plan.trackAccess != plan.profile {
					t.Fatalf("production sampling diverged: timing=%t tracking=%t", plan.profile, plan.trackAccess)
				}
			}
			if sampled != test.want {
				t.Fatalf("sampled calls = %d at interval %d, want %d", sampled, test.interval, test.want)
			}
		})
	}
}

func TestPredictSamplingPositionsRotateAcrossBlocks(t *testing.T) {
	contract := storage.Address{19: 77}
	code := []byte{opcodes.OpPush1, 1, opcodes.OpPop}
	transactions := makePredictTransactions(64, contract, 0)
	state := storage.NewMemoryState()
	if err := state.SetCode(contract, code); err != nil {
		t.Fatal(err)
	}

	for _, interval := range []int{16, 64} {
		t.Run(fmt.Sprintf("interval=%d", interval), func(t *testing.T) {
			config := DefaultGearConfig()
			config.Policy = PredictPolicy
			config.PredictSampleInterval = interval
			gear, err := NewGearStick(config, nil)
			if err != nil {
				t.Fatal(err)
			}
			entry := gear.insertPrediction(predictionKey{codeHash: storage.CodeHash(code)})
			entry.samples = 1
			seen := make([]int, len(transactions))
			period := interval
			for blockPhase := 0; blockPhase < period; blockPhase++ {
				gear.predictBlockNumber = uint64(blockPhase)
				plans, _, err := gear.planPredictBlock(state, transactions)
				if err != nil {
					t.Fatal(err)
				}
				sampled := 0
				for index, plan := range plans {
					if !plan.profile {
						continue
					}
					seen[index]++
					sampled++
				}
				if want := len(transactions) / interval; sampled != want {
					t.Fatalf("phase %d sampled %d calls, want %d", blockPhase, sampled, want)
				}
			}
			for index, count := range seen {
				if count != 1 {
					t.Fatalf("transaction position %d sampled %d times across one phase rotation, want once", index, count)
				}
			}
		})
	}
}

func TestPredictSlotDistributionDriftCanChooseWrongMode(t *testing.T) {
	tests := []struct {
		name          string
		trainingSlots []byte
		targetSlots   []byte
		wantMode      ExecutionMode
	}{
		{
			name:          "shared training then independent slots",
			trainingSlots: repeatSlot(1, 64),
			targetSlots:   sequentialSlots(2, 64),
			wantMode:      ModeSerial,
		},
		{
			name:          "independent training then shared slot",
			trainingSlots: sequentialSlots(2, 64),
			targetSlots:   repeatSlot(1, 64),
			wantMode:      ModeParallel,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, _, _, mode, err := newPredictSlotDriftFixture(test.trainingSlots, test.targetSlots)
			if err != nil {
				t.Fatal(err)
			}
			if mode != test.wantMode {
				t.Fatalf("selected mode after slot-distribution drift = %s, want %s", mode, test.wantMode)
			}
		})
	}
}

func TestPredictSlotChangeRecoveryAcrossFiveHundredBlocks(t *testing.T) {
	transitions := []struct {
		name          string
		trainingSlots []byte
		targetSlots   []byte
		wantMode      ExecutionMode
	}{
		{
			name:          "shared-to-independent",
			trainingSlots: repeatSlot(1, 64),
			targetSlots:   sequentialSlots(2, 64),
			wantMode:      ModeParallel,
		},
		{
			name:          "independent-to-shared",
			trainingSlots: sequentialSlots(2, 64),
			targetSlots:   repeatSlot(1, 64),
			wantMode:      ModeSerial,
		},
	}
	for _, phaseFloor := range []int{5, 6, 7, 8} {
		intervals := []int{16}
		if phaseFloor == 6 {
			intervals = []int{16, 64}
		}
		if phaseFloor == 8 {
			intervals = []int{8, 16, 32, 64}
		}
		for _, interval := range intervals {
			for _, transition := range transitions {
				t.Run(fmt.Sprintf("phases=%d/interval=%d/%s", phaseFloor, interval, transition.name), func(t *testing.T) {
					contract := storage.Address{19: 245}
					code := append(keccakLoopCode(255), runtimeStorageUpdateCode()...)
					state := storage.NewMemoryState()
					if err := state.SetCode(contract, code); err != nil {
						t.Fatal(err)
					}
					training := makeSlotTransactions(contract, transition.trainingSlots, 0)
					for index := range training {
						training[index].GasLimit = 1_000_000
						if err := state.SetBalance(training[index].From, storage.Word{31: 2}); err != nil {
							t.Fatal(err)
						}
					}
					config := DefaultGearConfig()
					config.Policy = PredictPolicy
					config.PredictSampleInterval = interval
					config.PredictMinSlotPhases = phaseFloor
					gear, err := NewGearStick(config, nil)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := gear.ExecuteBlock(state, training); err != nil {
						t.Fatalf("training block: %v", err)
					}

					firstCorrect := 0
					stableCorrect := 0
					correctCount := 0
					correctStreak := 0
					var reexecutions uint64

					for blockIndex := 0; blockIndex < 500; blockIndex++ {
						transactions := makeSlotTransactions(contract, transition.targetSlots, uint64(blockIndex+1))
						for index := range transactions {
							transactions[index].GasLimit = 1_000_000
						}
						_, stats, err := gear.planPredictBlock(state, transactions)
						if err != nil {
							t.Fatalf("plan block %d: %v", blockIndex+1, err)
						}
						mode, _, _ := SelectPredictMode(stats, gear.config)
						blockNumber := blockIndex + 1
						if mode == transition.wantMode {
							correctCount++
							correctStreak++
							if firstCorrect == 0 {
								firstCorrect = blockNumber
							}
							if stableCorrect == 0 && correctStreak == 10 {
								stableCorrect = blockNumber - 9
							}
						} else {
							correctStreak = 0

						}
						result, err := gear.ExecuteBlock(state, transactions)
						if err != nil {
							t.Fatalf("execute block %d: %v", blockNumber, err)
						}
						for _, count := range result.Reexecutions {
							reexecutions += count
						}
					}
					if stableCorrect == 0 || stableCorrect > 2*interval {
						t.Fatalf("predictor did not recover within two sample rotations: stable block=%d, interval=%d", stableCorrect, interval)
					}

					t.Logf("phase-floor=%d interval=%d transition=%s first-correct=%d first-10-consecutive=%d correct=%d/500 reexecutions=%d",
						phaseFloor, interval, transition.name, firstCorrect, stableCorrect, correctCount, reexecutions)
				})
			}
		}
	}
}

func TestPredictReusesCodeInfoForConsecutiveDestinationsWithinBlock(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}

	state := &countingCodeInfoState{MemoryState: storage.NewMemoryState()}
	transactions := makePredictTransactions(8, storage.Address{19: 77}, 0)
	if _, _, err := gear.planPredictBlock(state, transactions); err != nil {
		t.Fatal(err)
	}
	if state.codeInfoReads != 1 {
		t.Fatalf("GetCodeInfo calls for one block = %d, want 1", state.codeInfoReads)
	}

	if _, _, err := gear.planPredictBlock(state, transactions); err != nil {
		t.Fatal(err)
	}
	if state.codeInfoReads != 2 {
		t.Fatalf("GetCodeInfo calls across two blocks = %d, want 2", state.codeInfoReads)
	}
}

type countingCodeInfoState struct {
	*storage.MemoryState
	codeInfoReads int
}

func (state *countingCodeInfoState) GetCodeInfo(address storage.Address) (storage.CodeInfo, error) {
	state.codeInfoReads++
	return state.MemoryState.GetCodeInfo(address)
}

func TestPredictPlainTransfersSkipPredictionCache(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	state := storage.NewMemoryState()
	transactions := []core.Transaction{{
		From:     storage.Address{19: 1},
		To:       addressPointer(storage.Address{19: 22}),
		GasLimit: 21_000,
		Value:    storage.Word{31: 1},
	}}

	plans, stats, err := gear.planPredictBlock(state, transactions)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || !plans[0].plain || stats.UnknownCalls != 0 || stats.WorkNS != 0 {
		t.Fatalf("plain transfer prediction = plans:%+v stats:%+v", plans, stats)
	}
	if gear.predictionCacheSize() != 0 {
		t.Fatalf("plain transfer populated cache with %d entries", gear.predictionCacheSize())
	}
}

func TestPredictSlotCountsReplacePreviousBlockObservations(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	key := predictionKey{selector: [4]byte{1}}
	plan := []predictedTransaction{{key: key, cacheable: true, profile: true, samplePeriod: 1}}
	oldSlot := storage.Word{31: 1}
	newSlot := storage.Word{31: 2}
	write := func(slot storage.Word) []analyzer.TransactionAccess {
		return []analyzer.TransactionAccess{{Writes: []storage.StateAccess{{Kind: storage.StorageAccess, Slot: slot}}}}
	}

	gear.updatePredictions(plan, write(oldSlot), nil)
	gear.updatePredictions(plan, write(newSlot), nil)

	entry := gear.predictions[key]
	if entry == nil {
		t.Fatal("prediction entry was not created")
	}
	if _, exists := entry.slotCounts[oldSlot]; exists {
		t.Fatalf("slot from previous block was retained: %v", oldSlot)
	}
	if got := entry.slotCounts[newSlot]; got != 1 {
		t.Fatalf("latest slot count = %d, want 1", got)
	}
	if entry.slotSamples != 1 {
		t.Fatalf("slot sample count = %d, want 1 sample in the current phase", entry.slotSamples)
	}
}

func TestPredictionCacheEvictionDuringProfileUpdateIsSafe(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.MaxPredictionEntries = 1
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	plans := []predictedTransaction{
		{key: predictionKey{selector: [4]byte{1}}, cacheable: true, profile: true, samplePeriod: 1},
		{key: predictionKey{selector: [4]byte{2}}, cacheable: true, profile: true, samplePeriod: 1},
	}
	accesses := []analyzer.TransactionAccess{
		{Writes: []storage.StateAccess{{Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}}},
		{Writes: []storage.StateAccess{{Kind: storage.StorageAccess, Slot: storage.Word{31: 2}}}},
	}

	gear.updatePredictions(plans, accesses, nil)

	if gear.predictionCacheSize() != 1 {
		t.Fatalf("prediction cache size = %d, want bound of 1", gear.predictionCacheSize())
	}
	if gear.predictions[plans[1].key] == nil {
		t.Fatal("most recent prediction was evicted")
	}
}

func TestPredictionCacheIsBoundedAndAveragesTimes(t *testing.T) {
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.MaxPredictionEntries = 2
	config.MaxPredictedSlotsPerEntry = 2
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}

	key1 := predictionKey{selector: [4]byte{1}}
	entry := gear.insertPrediction(key1)
	entry.addTime(100)
	entry.addTime(300)
	if entry.averageNS != 200 || entry.samples != 2 {
		t.Fatalf("running average = %d ns across %d samples, want 200/2", entry.averageNS, entry.samples)
	}
	gear.insertPrediction(predictionKey{selector: [4]byte{2}})
	gear.insertPrediction(predictionKey{selector: [4]byte{3}})
	if gear.predictionCacheSize() != 2 {
		t.Fatalf("prediction cache size = %d, want bound of 2", gear.predictionCacheSize())
	}
	if gear.predictions[key1] != nil {
		t.Fatal("oldest prediction was not evicted")
	}
}

func makeSlotTransactions(contract storage.Address, slots []byte, nonce uint64) []core.Transaction {
	transactions := make([]core.Transaction, len(slots))
	for index, slot := range slots {
		target := contract
		input := make([]byte, 32)
		input[31] = slot
		transactions[index] = core.Transaction{
			From:     storage.Address{17: 0xD0, 18: byte(index), 19: byte(index + 1)},
			To:       &target,
			Nonce:    nonce,
			GasLimit: 30_000,
			Data:     input,
		}
	}
	return transactions
}

func makePredictTransactions(count int, contract storage.Address, nonce uint64) []core.Transaction {
	transactions := make([]core.Transaction, count)
	for index := range transactions {
		target := contract
		transactions[index] = core.Transaction{
			From:     storage.Address{18: 1, 19: byte(index + 1)},
			To:       &target,
			Nonce:    nonce,
			GasLimit: 30_000,
		}
	}
	return transactions
}

func addressPointer(address storage.Address) *storage.Address { return &address }

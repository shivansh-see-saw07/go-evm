package blockstm

import (
	"fmt"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type gearBenchmarkWorkload struct {
	blocks       [][]core.Transaction
	contract     storage.Address
	code         []byte
	sharedSender bool
}

func BenchmarkGearWorkloads(b *testing.B) {
	workloads := []struct {
		name string
		make func() gearBenchmarkWorkload
	}{
		{name: "light-independent", make: func() gearBenchmarkWorkload { return makeGearWorkload("light", 32, 8) }},
		{name: "heavy-independent", make: func() gearBenchmarkWorkload { return makeGearWorkload("heavy", 32, 8) }},
		{name: "mixed-light-heavy", make: func() gearBenchmarkWorkload { return makeGearWorkload("mixed", 32, 8) }},
		{name: "hot-sender", make: func() gearBenchmarkWorkload { return makeGearWorkload("hot", 32, 8) }},
		{name: "contended-storage", make: func() gearBenchmarkWorkload { return makeGearWorkload("storage", 64, 8) }},
		{name: "alternating-light-heavy", make: func() gearBenchmarkWorkload { return makeGearWorkload("alternating", 32, 8) }},
	}
	for _, workload := range workloads {
		b.Run(workload.name, func(b *testing.B) {
			for _, mode := range []string{"serial", "serial-mode", "parallel-4", "auto-retry", "auto-timing", "auto-predict"} {
				b.Run(mode, func(b *testing.B) {
					runGearWorkloadBenchmark(b, workload.make(), mode)
				})
			}
		})
	}
}

// BenchmarkPredictGeneralization keeps the policy's overhead setting fixed and
// measures workloads kept separate from overhead calibration.
func BenchmarkPredictGeneralization(b *testing.B) {
	workloads := []struct {
		name string
		make func() gearBenchmarkWorkload
	}{
		{name: "light", make: func() gearBenchmarkWorkload { return makeGearWorkload("light", 64, 8) }},
		{name: "heavy", make: func() gearBenchmarkWorkload { return makeGearWorkload("heavy", 64, 8) }},
		{name: "mixed", make: func() gearBenchmarkWorkload { return makeGearWorkload("mixed", 64, 8) }},
		{name: "alternating", make: func() gearBenchmarkWorkload { return makeGearWorkload("alternating", 64, 8) }},
		{name: "shared-slots-25pct", make: func() gearBenchmarkWorkload { return makeRuntimeConflictWorkload(64, 25, 8) }},
		{name: "shared-slots-50pct", make: func() gearBenchmarkWorkload { return makeRuntimeConflictWorkload(64, 50, 8) }},
	}
	for _, workload := range workloads {
		b.Run(workload.name, func(b *testing.B) {
			for _, mode := range []string{"serial-mode", "parallel-4", "auto-predict-floor-6", "auto-predict-floor-8"} {
				b.Run(mode, func(b *testing.B) {
					runGearWorkloadBenchmark(b, workload.make(), mode)
				})
			}
		})
	}
}

// BenchmarkPredictOverheadCalibration measures serial and parallel execution of
// light transfers. Use the measured per-block differences as an input to
// PredictOverheadPerTx; do not tune this on the generalization workloads.
func BenchmarkPredictOverheadCalibration(b *testing.B) {
	for _, blockSize := range []int{16, 64, 256, 1_024} {
		workload := makeGearWorkload("light", blockSize, 1)
		b.Run(fmt.Sprintf("tx=%d", blockSize), func(b *testing.B) {
			for _, mode := range []string{"serial-mode", "parallel-4"} {
				b.Run(mode, func(b *testing.B) {
					runGearWorkloadBenchmark(b, workload, mode)
				})
			}
		})
	}
}

// BenchmarkPredictDecisionTime measures planning and pure selection separately
// from transaction execution. It reports nanoseconds per block decision.
func BenchmarkPredictDecisionTime(b *testing.B) {
	workloads := []struct {
		name string
		make func() gearBenchmarkWorkload
	}{
		{name: "light", make: func() gearBenchmarkWorkload { return makeGearWorkload("light", 64, 8) }},
		{name: "heavy", make: func() gearBenchmarkWorkload { return makeGearWorkload("heavy", 64, 8) }},
		{name: "mixed", make: func() gearBenchmarkWorkload { return makeGearWorkload("mixed", 64, 8) }},
		{name: "alternating", make: func() gearBenchmarkWorkload { return makeGearWorkload("alternating", 64, 8) }},
		{name: "shared-slots-25pct", make: func() gearBenchmarkWorkload { return makeRuntimeConflictWorkload(64, 25, 8) }},
		{name: "shared-slots-50pct", make: func() gearBenchmarkWorkload { return makeRuntimeConflictWorkload(64, 50, 8) }},
	}
	for _, workloadCase := range workloads {
		b.Run(workloadCase.name, func(b *testing.B) {
			workload := workloadCase.make()
			state := storage.NewMemoryState()
			if len(workload.code) > 0 {
				if err := state.SetCode(workload.contract, workload.code); err != nil {
					b.Fatal(err)
				}
			}
			config := DefaultGearConfig()
			config.Policy = PredictPolicy
			gear, err := NewGearStick(config, nil)
			if err != nil {
				b.Fatal(err)
			}
			for _, block := range workload.blocks {
				for _, tx := range block {
					if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
						b.Fatal(err)
					}
				}
			}
			for _, block := range workload.blocks {
				plans, _, err := gear.planPredictBlock(state, block)
				if err != nil {
					b.Fatal(err)
				}
				result, elapsed, err := executePredictSerialBlock(state, block, plans)
				if err != nil {
					b.Fatal(err)
				}
				gear.updatePredictions(plans, result.Accesses, elapsed)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				for _, block := range workload.blocks {
					_, stats, err := gear.planPredictBlock(state, block)
					if err != nil {
						b.Fatal(err)
					}
					_, _, _ = SelectPredictMode(stats, gear.config)
				}
			}
			if b.N > 0 {
				decisions := float64(b.N * len(workload.blocks))
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/decisions, "ns/decision")
			}
		})
	}
}

// BenchmarkPredictStageBreakdown separates planning, the serial execution path
// with optional tracking/timing, and cache-update work. Setup and warm-up are
// outside the timed regions.
func BenchmarkPredictStageBreakdown(b *testing.B) {
	workloads := []struct {
		name string
		make func() gearBenchmarkWorkload
	}{
		{name: "light", make: func() gearBenchmarkWorkload { return makeGearWorkload("light", 64, 1) }},
		{name: "shared-slots-25pct", make: func() gearBenchmarkWorkload { return makeRuntimeConflictWorkload(64, 25, 1) }},
		{name: "shared-slots-50pct", make: func() gearBenchmarkWorkload { return makeRuntimeConflictWorkload(64, 50, 1) }},
	}
	for _, workloadCase := range workloads {
		b.Run(workloadCase.name, func(b *testing.B) {
			workload := workloadCase.make()
			block := workload.blocks[0]
			config := DefaultGearConfig()
			config.Policy = PredictPolicy
			gear, err := NewGearStick(config, nil)
			if err != nil {
				b.Fatal(err)
			}

			trainingState, err := newPredictBenchmarkState(workload, block)
			if err != nil {
				b.Fatal(err)
			}
			trainingPlans, _, err := gear.planPredictBlock(trainingState, block)
			if err != nil {
				b.Fatal(err)
			}
			trainingResult, elapsed, err := executePredictSerialBlock(trainingState, block, trainingPlans)
			if err != nil {
				b.Fatal(err)
			}
			gear.updatePredictions(trainingPlans, trainingResult.Accesses, elapsed)
			warmPlans, _, err := gear.planPredictBlock(trainingState, block)
			if err != nil {
				b.Fatal(err)
			}

			b.Run("plan", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if _, _, err := gear.planPredictBlock(trainingState, block); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("serial-execute", func(b *testing.B) {
				state, err := newPredictBenchmarkState(workload, block)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					reset := state.Snapshot()
					if _, _, err := executePredictSerialBlock(state, block, warmPlans); err != nil {
						b.Fatal(err)
					}
					if err := state.RevertToSnapshot(reset); err != nil {
						b.Fatal(err)
					}
				}
			})
			untrackedPlans := append([]predictedTransaction(nil), warmPlans...)
			for index := range untrackedPlans {
				untrackedPlans[index].profile = false
			}
			b.Run("serial-execute-untracked", func(b *testing.B) {
				state, err := newPredictBenchmarkState(workload, block)
				if err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					reset := state.Snapshot()
					if _, _, err := executePredictSerialBlock(state, block, untrackedPlans); err != nil {
						b.Fatal(err)
					}
					if err := state.RevertToSnapshot(reset); err != nil {
						b.Fatal(err)
					}
				}
			})
			b.Run("profile-update", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					gear.updatePredictions(warmPlans, trainingResult.Accesses, elapsed)
				}
			})
		})
	}
}

func BenchmarkPredictSamplingCosts(b *testing.B) {
	for _, interval := range []int{1, 4, 8, 16, 32, 64} {
		b.Run(fmt.Sprintf("interval=%d", interval), func(b *testing.B) {
			workload := makeRuntimeConflictWorkload(64, 25, 2)
			config := DefaultGearConfig()
			config.Policy = PredictPolicy
			config.PredictSampleInterval = interval
			gear, err := NewGearStick(config, nil)
			if err != nil {
				b.Fatal(err)
			}
			state := storage.NewMemoryState()
			if err := state.SetCode(workload.contract, workload.code); err != nil {
				b.Fatal(err)
			}
			for _, block := range workload.blocks {
				for _, tx := range block {
					if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
						b.Fatal(err)
					}
				}
			}
			trainingPlans, _, err := gear.planPredictBlock(state, workload.blocks[0])
			if err != nil {
				b.Fatal(err)
			}
			trainingResult, elapsed, err := executePredictSerialBlock(state, workload.blocks[0], trainingPlans)
			if err != nil {
				b.Fatal(err)
			}
			gear.updatePredictions(trainingPlans, trainingResult.Accesses, elapsed)
			plans, _, err := gear.planPredictBlock(state, workload.blocks[1])
			if err != nil {
				b.Fatal(err)
			}
			sampleCount := 0
			for _, plan := range plans {
				if plan.profile {
					sampleCount++
				}
			}

			for _, variant := range []string{"none", "timing-only", "tracking-only", "timing-and-tracking"} {
				variant := variant
				variantPlans := append([]predictedTransaction(nil), plans...)
				for index := range variantPlans {
					sampled := plans[index].profile
					switch variant {
					case "none":
						variantPlans[index].profile = false
						variantPlans[index].trackAccess = false
					case "timing-only":
						variantPlans[index].profile = sampled
						variantPlans[index].trackAccess = false
					case "tracking-only":
						variantPlans[index].profile = false
						variantPlans[index].trackAccess = sampled
					case "timing-and-tracking":
						variantPlans[index].profile = sampled
						variantPlans[index].trackAccess = sampled
					}
				}
				b.Run(variant, func(b *testing.B) {
					b.ReportAllocs()
					b.ReportMetric(float64(sampleCount), "samples/block")
					for i := 0; i < b.N; i++ {
						reset := state.Snapshot()
						if _, _, err := executePredictSerialBlock(state, workload.blocks[1], variantPlans); err != nil {
							b.Fatal(err)
						}
						if err := state.RevertToSnapshot(reset); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		})
	}
}

func BenchmarkPredictSlotDrift(b *testing.B) {
	for _, drift := range []struct {
		name          string
		trainingSlots []byte
		targetSlots   []byte
	}{
		{name: "shared-to-independent", trainingSlots: repeatSlot(1, 64), targetSlots: sequentialSlots(2, 64)},
		{name: "independent-to-shared", trainingSlots: sequentialSlots(2, 64), targetSlots: repeatSlot(1, 64)},
	} {
		b.Run(drift.name, func(b *testing.B) {
			for _, mode := range []string{"serial", "parallel-4", "auto"} {
				b.Run(mode, func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					var retryCount uint64
					var selectedMode ExecutionMode
					for i := 0; i < b.N; i++ {
						b.StopTimer()
						state, gear, transactions, predictedMode, err := newPredictSlotDriftFixture(
							drift.trainingSlots, drift.targetSlots,
						)
						if err != nil {
							b.Fatal(err)
						}
						b.StartTimer()
						var result *BlockResult
						switch mode {
						case "serial":
							result, err = ExecuteBlockWithMode(state, transactions, ModeSerial, 0)
						case "parallel-4":
							result, err = ExecuteBlock(state, transactions, 4)
						case "auto":
							selectedMode = predictedMode
							result, err = gear.ExecuteBlock(state, transactions)
						}
						if err != nil {
							b.Fatal(err)
						}
						b.StopTimer()
						for _, reexecutions := range result.Reexecutions {
							retryCount += reexecutions
						}
					}
					if b.N > 0 {
						b.ReportMetric(float64(retryCount)/float64(b.N), "reexec/block")
						if mode == "auto" {
							b.ReportMetric(float64(selectedMode), "selected-mode")
						}
					}
				})
			}
		})
	}
}

func newPredictSlotDriftFixture(
	trainingSlots, targetSlots []byte,
) (*storage.MemoryState, *GearStick, []core.Transaction, ExecutionMode, error) {
	contract := storage.Address{19: 244}
	code := append(keccakLoopCode(255), runtimeStorageUpdateCode()...)
	state := storage.NewMemoryState()
	if err := state.SetCode(contract, code); err != nil {
		return nil, nil, nil, ModeSerial, err
	}
	training := makeSlotTransactions(contract, trainingSlots, 0)
	target := makeSlotTransactions(contract, targetSlots, 1)
	for _, tx := range append(training, target...) {
		if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
			return nil, nil, nil, ModeSerial, err
		}
	}
	for index := range training {
		training[index].GasLimit = 1_000_000
		target[index].GasLimit = 1_000_000
	}
	config := DefaultGearConfig()
	config.Policy = PredictPolicy
	config.PredictSampleInterval = 1
	gear, err := NewGearStick(config, nil)
	if err != nil {
		return nil, nil, nil, ModeSerial, err
	}
	if _, err := gear.ExecuteBlock(state, training); err != nil {
		return nil, nil, nil, ModeSerial, err
	}
	_, stats, err := gear.planPredictBlock(state, target)
	if err != nil {
		return nil, nil, nil, ModeSerial, err
	}
	mode, _, _ := SelectPredictMode(stats, gear.config)
	return state, gear, target, mode, nil
}

func repeatSlot(slot byte, count int) []byte {
	slots := make([]byte, count)
	for index := range slots {
		slots[index] = slot
	}
	return slots
}

func sequentialSlots(first byte, count int) []byte {
	slots := make([]byte, count)
	for index := range slots {
		slots[index] = first + byte(index)
	}
	return slots
}

func newPredictBenchmarkState(workload gearBenchmarkWorkload, block []core.Transaction) (*storage.MemoryState, error) {
	state := storage.NewMemoryState()
	if len(workload.code) > 0 {
		if err := state.SetCode(workload.contract, workload.code); err != nil {
			return nil, err
		}
	}
	for _, tx := range block {
		if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
			return nil, err
		}
	}
	return state, nil
}

func BenchmarkGearWorkThreshold(b *testing.B) {
	for _, workload := range []struct {
		name string
		data gearBenchmarkWorkload
	}{
		{name: "light", data: makeGearWorkload("light", 32, 8)},
		{name: "heavy", data: makeGearWorkload("heavy", 32, 8)},
		{name: "storage", data: makeGearWorkload("storage", 64, 8)},
		{name: "alternating", data: makeGearWorkload("alternating", 32, 8)},
	} {
		b.Run(workload.name, func(b *testing.B) {
			for _, threshold := range []uint64{0, 50_000, 100_000, 250_000, 500_000, 1_000_000} {
				b.Run(fmt.Sprintf("gas=%d", threshold), func(b *testing.B) {
					config := DefaultGearConfig()
					config.Policy = RetryBasedPolicy
					config.MinExpectedWork = threshold
					runGearWorkloadBenchmarkWithConfig(b, workload.data, "auto", config)
				})
			}
		})
	}
}

func BenchmarkGearTransactionThreshold(b *testing.B) {
	for _, workload := range []struct {
		name string
		data gearBenchmarkWorkload
	}{
		{name: "tiny", data: makeGearWorkload("tiny", 1, 1)},
		{name: "heavy", data: makeGearWorkload("heavy", 32, 8)},
		{name: "storage", data: makeGearWorkload("storage", 64, 8)},
	} {
		b.Run(workload.name, func(b *testing.B) {
			for _, minimum := range []int{1, 2, 8, 16, 32, 64} {
				b.Run(fmt.Sprintf("transactions=%d", minimum), func(b *testing.B) {
					config := DefaultGearConfig()
					config.Policy = RetryBasedPolicy
					config.MinTransactions = minimum
					runGearWorkloadBenchmarkWithConfig(b, workload.data, "auto", config)
				})
			}
		})
	}
}

func BenchmarkGearProbeInterval(b *testing.B) {
	workload := makeGearWorkload("storage", 64, 8)
	for _, interval := range []int{16, 64, 128, 256, 512} {
		b.Run(fmt.Sprintf("blocks=%d", interval), func(b *testing.B) {
			config := DefaultGearConfig()
			config.Policy = RetryBasedPolicy
			config.ProbeInterval = interval
			runGearWorkloadBenchmarkWithConfig(b, workload, "auto", config)
		})
	}
}

func BenchmarkGearTinyDecisionOverhead(b *testing.B) {
	workload := makeGearWorkload("tiny", 1, 1)
	for _, mode := range []string{"serial", "serial-mode", "auto"} {
		b.Run(mode, func(b *testing.B) {
			runGearWorkloadBenchmark(b, workload, mode)
		})
	}
}

// Recovery benchmarks establish a serial retry verdict, then feed independent
// heavy blocks until a parallel probe succeeds. Use -benchtime=1x with -count=10:
// the fixed policy intentionally takes up to 512 serial blocks to probe.
func BenchmarkGearRecovery(b *testing.B) {
	for _, policy := range []struct {
		name     string
		interval int
		max      int
		backoff  ProbeBackoffPolicy
	}{
		{name: "fixed-512", interval: 512, max: 512, backoff: FixedProbeBackoff},
		{name: "exponential-8-to-512", interval: 8, max: 512, backoff: ExponentialProbeBackoff},
	} {
		b.Run(policy.name, func(b *testing.B) {
			var serialBeforeProbe, blocksToParallel int
			b.ReportMetric(0, "serial-blocks")
			b.ReportMetric(0, "blocks-to-parallel")
			b.ResetTimer()
			for iteration := 0; iteration < b.N; iteration++ {
				serialCount, totalCount := runGearRecoverySequence(b, policy.interval, policy.max, policy.backoff)
				serialBeforeProbe += serialCount
				blocksToParallel += totalCount
			}
			if b.N > 0 {
				b.ReportMetric(float64(serialBeforeProbe)/float64(b.N), "serial-blocks")
				b.ReportMetric(float64(blocksToParallel)/float64(b.N), "blocks-to-parallel")
			}
		})
	}
}

func BenchmarkGearTimingRecovery(b *testing.B) {
	var serialHeavyBlocks, blocksToParallel int
	b.ReportMetric(0, "serial-heavy-blocks")
	b.ReportMetric(0, "blocks-to-parallel")
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		serialCount, totalCount := runTimingRecoverySequence(b)
		serialHeavyBlocks += serialCount
		blocksToParallel += totalCount
	}
	if b.N > 0 {
		b.ReportMetric(float64(serialHeavyBlocks)/float64(b.N), "serial-heavy-blocks")
		b.ReportMetric(float64(blocksToParallel)/float64(b.N), "blocks-to-parallel")
	}
}

func runTimingRecoverySequence(b *testing.B) (int, int) {
	contended := makeRuntimeConflictWorkload(64, 100, 2)
	heavy := makeGearWorkload("heavy", 32, 40)
	heavy.code = keccakLoopCode(64)
	for blockIndex := range heavy.blocks {
		for txIndex := range heavy.blocks[blockIndex] {
			heavy.blocks[blockIndex][txIndex].From[17] = 0xC0
		}
	}
	state := storage.NewMemoryState()
	if err := state.SetCode(contended.contract, contended.code); err != nil {
		b.Fatal(err)
	}
	if err := state.SetCode(heavy.contract, heavy.code); err != nil {
		b.Fatal(err)
	}
	for _, block := range append(append([][]core.Transaction(nil), contended.blocks...), heavy.blocks...) {
		for _, tx := range block {
			if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
				b.Fatal(err)
			}
		}
	}
	config := DefaultGearConfig()
	config.Policy = TimingBasedPolicy
	config.ProbeInterval = 8
	config.MaxProbeInterval = 512
	config.ProbeBackoff = ExponentialProbeBackoff
	gear, err := NewGearStick(config, nil)
	if err != nil {
		b.Fatal(err)
	}
	for index, block := range contended.blocks {
		if _, err := gear.ExecuteBlock(state, block); err != nil {
			b.Fatalf("contended timing block %d: %v", index, err)
		}
	}
	if gear.serialTimingSamples == 0 || gear.parallelTimingSamples == 0 || gear.timingPreferredMode != ModeSerial {
		b.Fatalf("contention did not establish serial timing preference: serial=%g parallel=%g preferred=%s",
			gear.serialNSPerGas, gear.parallelNSPerGas, gear.timingPreferredMode)
	}
	serialBlocks := 0
	for blockIndex, block := range heavy.blocks {
		parallelBefore := gear.parallelBlocks
		if _, err := gear.ExecuteBlock(state, block); err != nil {
			b.Fatalf("heavy timing block %d: %v", blockIndex, err)
		}
		if gear.parallelBlocks > parallelBefore && gear.timingPreferredMode == ModeParallel {
			return serialBlocks, blockIndex + 1
		}
		if gear.parallelBlocks == parallelBefore {
			serialBlocks++
		}
	}
	b.Fatalf("timing selector did not recover: preferred=%s serial=%g parallel=%g interval=%d",
		gear.timingPreferredMode, gear.serialNSPerGas, gear.parallelNSPerGas, gear.currentProbeInterval)
	return 0, 0
}

// Compare how often each policy pays for an expensive parallel attempt while
// conflicts persist. Sixty-four blocks expose the early exponential probes.
func BenchmarkGearBackoffContendedCost(b *testing.B) {
	workload := makeRuntimeConflictWorkload(64, 50, 64)
	for _, policy := range []struct {
		name     string
		interval int
		max      int
		backoff  ProbeBackoffPolicy
	}{
		{name: "fixed-512", interval: 512, max: 512, backoff: FixedProbeBackoff},
		{name: "exponential-8-to-512", interval: 8, max: 512, backoff: ExponentialProbeBackoff},
	} {
		b.Run(policy.name, func(b *testing.B) {
			config := DefaultGearConfig()
			config.Policy = RetryBasedPolicy
			config.ProbeInterval = policy.interval
			config.MaxProbeInterval = policy.max
			config.ProbeBackoff = policy.backoff
			runGearWorkloadBenchmarkWithConfig(b, workload, "auto", config)
		})
	}
}

// Keep the selector's default gas and retry thresholds unchanged while varying
// contention, block size, and work just above the minimum-work gate.
func BenchmarkGearConflictMatrix(b *testing.B) {
	for _, blockSize := range []int{8, 32, 64} {
		for _, conflictPercent := range []int{0, 25, 50} {
			workload := makeRuntimeConflictWorkload(blockSize, conflictPercent, 8)
			name := fmt.Sprintf("conflicts=%d%%/block=%d", conflictPercent, blockSize)
			b.Run(name, func(b *testing.B) {
				for _, mode := range []string{"serial", "serial-mode", "parallel-4", "auto-retry", "auto-timing"} {
					b.Run(mode, func(b *testing.B) {
						runGearWorkloadBenchmark(b, workload, mode)
					})
				}
			})
		}
	}
}

func BenchmarkGearWorkNearThreshold(b *testing.B) {
	const blockSize = 3
	const iterations = 214 // 16,697 measured gas/tx, or 50,091 gas/block.
	workload := makeGearWorkload("heavy", blockSize, 8)
	workload.code = keccakLoopCode(iterations)
	for _, mode := range []string{"serial", "serial-mode", "parallel-4", "auto-retry", "auto-timing"} {
		b.Run(mode, func(b *testing.B) {
			runGearWorkloadBenchmark(b, workload, mode)
		})
	}
}

func runGearWorkloadBenchmark(b *testing.B, workload gearBenchmarkWorkload, mode string) {
	runGearWorkloadBenchmarkWithConfig(b, workload, mode, DefaultGearConfig())
}

func runGearWorkloadBenchmarkWithConfig(b *testing.B, workload gearBenchmarkWorkload, mode string, config GearConfig) {
	b.ReportAllocs()
	b.ReportMetric(float64(len(workload.blocks)), "blocks/op")
	var selectedParallel int
	var reexecutions uint64
	var gear *GearStick
	if mode == "auto" || mode == "auto-retry" || mode == "auto-timing" || mode == "auto-predict" || mode == "auto-predict-floor-6" || mode == "auto-predict-floor-8" {
		if mode == "auto-retry" {
			config.Policy = RetryBasedPolicy
		}
		if mode == "auto-predict" || mode == "auto-predict-floor-6" || mode == "auto-predict-floor-8" {
			config.Policy = PredictPolicy
		}
		if mode == "auto-predict-floor-6" {
			config.PredictMinSlotPhases = 6
		}
		if mode == "auto-predict-floor-8" {
			config.PredictMinSlotPhases = 8
		}
		if mode == "auto-timing" {
			config.Policy = TimingBasedPolicy
			config.ProbeInterval = 8
			config.MaxProbeInterval = 512
			config.ProbeBackoff = ExponentialProbeBackoff
		}
		var err error
		gear, err = NewGearStick(config, nil)
		if err != nil {
			b.Fatal(err)
		}
	}
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		// Build a fresh fixture for every operation, but exclude construction and
		// seeding so each measured block sequence starts from the same state.
		b.StopTimer()
		state := storage.NewMemoryState()
		if len(workload.code) > 0 {
			if err := state.SetCode(workload.contract, workload.code); err != nil {
				b.Fatal(err)
			}
		}
		if workload.sharedSender {
			if err := state.SetBalance(workload.blocks[0][0].From, storage.Word{31: 1}); err != nil {
				b.Fatal(err)
			}
		} else {
			for _, block := range workload.blocks {
				for _, transaction := range block {
					if err := state.SetBalance(transaction.From, storage.Word{31: 2}); err != nil {
						b.Fatal(err)
					}
				}
			}
		}
		b.StartTimer()

		parallelBefore := 0
		if gear != nil {
			parallelBefore = gear.parallelBlocks
		}
		for _, block := range workload.blocks {
			switch mode {
			case "serial":
				for index, transaction := range block {
					if _, err := core.ProcessTransaction(state, transaction); err != nil {
						b.Fatalf("plain serial transaction %d: %v", index, err)
					}
				}
			case "serial-mode":
				if _, err := ExecuteBlockWithMode(state, block, ModeSerial, 4); err != nil {
					b.Fatal(err)
				}
			case "parallel-4":
				result, err := ExecuteBlock(state, block, 4)
				if err != nil {
					b.Fatal(err)
				}
				for _, count := range result.Reexecutions {
					reexecutions += count
				}
			case "auto", "auto-retry", "auto-timing", "auto-predict", "auto-predict-floor-6", "auto-predict-floor-8":
				result, err := gear.ExecuteBlock(state, block)
				if err != nil {
					b.Fatal(err)
				}
				for _, count := range result.Reexecutions {
					reexecutions += count
				}
			}
		}
		if gear != nil {
			selectedParallel += gear.parallelBlocks - parallelBefore
		}
	}
	if b.N > 0 {
		// ns/op and allocation metrics remain per full workload sequence;
		// normalize elapsed time only for the per-block metric.
		blocksPerRun := float64(len(workload.blocks))
		b.ReportMetric(float64(selectedParallel)/float64(b.N), "parallel-blocks/op")
		b.ReportMetric(float64(reexecutions)/float64(b.N)/blocksPerRun, "reexec/block")
		b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/blocksPerRun, "ns/block")
	}
}

func runGearRecoverySequence(b *testing.B, interval, maxInterval int, backoff ProbeBackoffPolicy) (int, int) {
	const contentionBlocks = 2
	const heavyBlocks = 2
	const serialWaitBlocks = 512
	contended := makeRuntimeConflictWorkload(64, 100, contentionBlocks)
	serialWait := makeGearWorkload("heavy", 3, serialWaitBlocks)
	serialWait.contract = storage.Address{19: 232}
	serialWait.code = keccakLoopCode(255)
	for blockIndex := range serialWait.blocks {
		for txIndex := range serialWait.blocks[blockIndex] {
			target := serialWait.contract
			serialWait.blocks[blockIndex][txIndex].To = &target
		}
	}
	heavy := makeGearWorkload("heavy", 3, heavyBlocks)
	heavy.code = keccakLoopCode(255)
	for blockIndex := range heavy.blocks {
		for txIndex := range heavy.blocks[blockIndex] {
			heavy.blocks[blockIndex][txIndex].From[17] = 0xC0
		}
	}
	blocks := make([][]core.Transaction, 0, contentionBlocks+serialWaitBlocks+heavyBlocks)
	blocks = append(blocks, contended.blocks...)
	blocks = append(blocks, serialWait.blocks...)
	blocks = append(blocks, heavy.blocks...)
	contract := contended.contract

	state := storage.NewMemoryState()
	if err := state.SetCode(contract, contended.code); err != nil {
		b.Fatal(err)
	}
	if err := state.SetCode(serialWait.contract, serialWait.code); err != nil {
		b.Fatal(err)
	}
	if err := state.SetCode(heavy.contract, heavy.code); err != nil {
		b.Fatal(err)
	}
	for _, block := range blocks {
		for _, tx := range block {
			if err := state.SetBalance(tx.From, storage.Word{31: 2}); err != nil {
				b.Fatal(err)
			}
		}
	}

	config := DefaultGearConfig()
	config.Policy = RetryBasedPolicy
	config.ProbeInterval = interval
	config.MaxProbeInterval = maxInterval
	config.ProbeBackoff = backoff
	gear, err := NewGearStick(config, nil)
	if err != nil {
		b.Fatal(err)
	}
	parallelBefore := gear.parallelBlocks
	serialBlocks := 0
	for blockIndex, block := range blocks {
		_, err := gear.ExecuteBlock(state, block)
		if err != nil {
			b.Fatalf("recovery block %d: %v", blockIndex, err)
		}
		if blockIndex == contentionBlocks-1 && gear.retryVerdict != RetryPreferSerial {
			b.Fatalf("contended setup produced verdict %v after %d parallel blocks (average gas/tx %d, estimated next work %d), want serial", gear.retryVerdict, gear.parallelBlocks, gear.averageGasPerTx, estimateExpectedWork(block, gear.averageGasPerTx, gear.gasByTarget))
		}
		if gear.parallelBlocks == parallelBefore {
			if blockIndex >= contentionBlocks {
				serialBlocks++
			}
		} else {
			parallelBefore = gear.parallelBlocks
			if blockIndex >= contentionBlocks && gear.retryVerdict == RetryPreferParallel {
				return serialBlocks, blockIndex - contentionBlocks + 1
			}
		}
	}
	b.Fatalf("gear did not return to parallel: verdict=%v interval=%d blocks_since_parallel=%d average_gas_per_tx=%d estimated_heavy_work=%d", gear.retryVerdict, gear.currentProbeInterval, gear.blocksSinceParallel, gear.averageGasPerTx, estimateExpectedWork(heavy.blocks[0], gear.averageGasPerTx, gear.gasByTarget))
	return 0, 0
}

// blockSize is transactions per block; blockCount is blocks per benchmark operation.
func makeRuntimeConflictWorkload(blockSize, conflictPercent, blockCount int) gearBenchmarkWorkload {
	contract := storage.Address{19: 231}
	workload := gearBenchmarkWorkload{
		blocks:   make([][]core.Transaction, blockCount),
		contract: contract,
		code:     runtimeStorageUpdateCode(),
	}
	conflictingCount := blockSize * conflictPercent / 100
	if conflictingCount == 0 && conflictPercent > 0 {
		conflictingCount = 1
	}
	for blockIndex := range workload.blocks {
		transactions := make([]core.Transaction, blockSize)
		for txIndex := range transactions {
			var slot byte
			if txIndex < conflictingCount {
				slot = 1
			} else {
				slot = byte(txIndex + 1)
				if slot == 1 {
					slot++
				}
			}
			input := make([]byte, 32)
			input[31] = slot
			target := contract
			senderIndex := blockIndex*blockSize + txIndex + 1
			transactions[txIndex] = core.Transaction{
				From:     storage.Address{17: 0xB0, 18: byte(senderIndex >> 8), 19: byte(senderIndex)},
				To:       &target,
				GasLimit: 30_000,
				Data:     input,
			}
		}
		workload.blocks[blockIndex] = transactions
	}
	return workload
}

func makeGearWorkload(kind string, blockSize, blockCount int) gearBenchmarkWorkload {
	workload := gearBenchmarkWorkload{
		blocks:   make([][]core.Transaction, blockCount),
		contract: storage.Address{19: 230},
	}
	switch kind {
	case "heavy":
		workload.code = keccakLoopCode(64)
	case "mixed":
		workload.code = keccakLoopCode(64)
	case "storage":
		workload.code = runtimeStorageUpdateCode()
	case "alternating":
		workload.code = keccakLoopCode(64)
	}

	var sharedSender storage.Address
	if kind == "hot" {
		sharedSender = storage.Address{19: 1}
		workload.sharedSender = true
	}
	for blockIndex := range workload.blocks {
		transactions := make([]core.Transaction, blockSize)
		for txIndex := range transactions {
			accountIndex := blockIndex*blockSize + txIndex + 1
			from := storage.Address{17: 0xA0, 18: byte(accountIndex >> 8), 19: byte(accountIndex)}
			if kind == "hot" {
				from = sharedSender
			}
			var target storage.Address
			switch kind {
			case "heavy":
				target = workload.contract
			case "mixed":
				if txIndex%2 == 0 {
					target = workload.contract
				} else {
					target = storage.Address{18: 4, 19: byte(txIndex + 1)}
				}
			case "storage":
				target = workload.contract
			case "alternating":
				if blockIndex%2 == 1 {
					target = workload.contract
				} else {
					target = storage.Address{18: 2, 19: byte(txIndex + 1)}
				}
			default:
				target = storage.Address{18: 3, 19: byte(txIndex + 1)}
			}
			nonce := uint64(0)
			if kind == "hot" {
				nonce = uint64(blockIndex*blockSize + txIndex)
			}
			gasLimit := uint64(30_000)
			if kind == "heavy" || (kind == "mixed" && txIndex%2 == 0) || (kind == "alternating" && blockIndex%2 == 1) {
				gasLimit = 1_000_000
			}
			value := storage.Word{31: 1}
			if kind == "hot" || kind == "heavy" || kind == "storage" || (kind == "mixed" && txIndex%2 == 0) || (kind == "alternating" && blockIndex%2 == 1) {
				value = storage.Word{}
			}
			transactions[txIndex] = core.Transaction{
				From:     from,
				To:       &target,
				Nonce:    nonce,
				Value:    value,
				GasLimit: gasLimit,
			}
			if kind == "storage" {
				transactions[txIndex].GasLimit = 30_000
				input := make([]byte, 32)
				input[31] = byte(txIndex/4%4 + 1)
				transactions[txIndex].Data = input
			}
		}
		if kind == "hot" {
			for txIndex := range transactions {
				transactions[txIndex].Nonce = uint64(blockIndex*blockSize + txIndex)
			}
		}
		workload.blocks[blockIndex] = transactions
	}
	return workload
}

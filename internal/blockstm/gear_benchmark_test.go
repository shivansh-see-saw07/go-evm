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
		{name: "hot-sender", make: func() gearBenchmarkWorkload { return makeGearWorkload("hot", 32, 8) }},
		{name: "contended-storage", make: func() gearBenchmarkWorkload { return makeGearWorkload("storage", 64, 8) }},
		{name: "alternating-light-heavy", make: func() gearBenchmarkWorkload { return makeGearWorkload("alternating", 32, 8) }},
	}
	for _, workload := range workloads {
		b.Run(workload.name, func(b *testing.B) {
			for _, mode := range []string{"serial", "serial-mode", "parallel-4", "auto-retry", "auto-timing"} {
				b.Run(mode, func(b *testing.B) {
					runGearWorkloadBenchmark(b, workload.make(), mode)
				})
			}
		})
	}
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
	if mode == "auto" || mode == "auto-retry" || mode == "auto-timing" {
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
			case "auto", "auto-retry", "auto-timing":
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
			if kind == "heavy" || (kind == "alternating" && blockIndex%2 == 1) {
				gasLimit = 1_000_000
			}
			value := storage.Word{31: 1}
			if kind == "hot" || kind == "heavy" || kind == "storage" || (kind == "alternating" && blockIndex%2 == 1) {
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

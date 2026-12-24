package blockstm

import (
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
	"github.com/shivansh-see-saw07/go-evm/internal/utils"
)

type ExecutionMode uint8

const (
	ModeSerial ExecutionMode = iota
	ModeParallel
	ModeAuto
)

func (mode ExecutionMode) String() string {
	switch mode {
	case ModeSerial:
		return "serial"
	case ModeParallel:
		return "parallel"
	case ModeAuto:
		return "auto"
	default:
		return "unknown"
	}
}

type RetryVerdict uint8

const (
	RetryUnknown RetryVerdict = iota
	RetryPreferSerial
	RetryPreferParallel
)

type GearPolicy uint8

const (
	RetryBasedPolicy GearPolicy = iota
	TimingBasedPolicy
	PredictPolicy
)

type ProbeBackoffPolicy uint8

const (
	FixedProbeBackoff ProbeBackoffPolicy = iota
	ExponentialProbeBackoff
)

type GearConfig struct {
	Policy                    GearPolicy
	Workers                   int
	MinTransactions           int
	MinExpectedWork           uint64
	SerialRetryThreshold      float64
	ParallelRetryThreshold    float64
	ProbeInterval             int
	MaxProbeInterval          int
	ProbeBackoff              ProbeBackoffPolicy
	TimingImprovement         float64
	TimingSmoothing           float64
	MaxTargetSamples          int
	PredictOverheadPerTx      time.Duration
	MaxPredictionEntries      int
	MaxPredictedSlotsPerEntry int
	// PredictSampleInterval controls the number of stratified samples per block.
	// Sampling positions rotate between blocks; new call types use the same schedule.
	PredictSampleInterval int
	// PredictMinSlotPhases is the minimum distinct phases learned before trusting slot history.
	PredictMinSlotPhases int
}

func DefaultGearConfig() GearConfig {
	return GearConfig{
		Policy:                    PredictPolicy,
		Workers:                   4,
		MinTransactions:           2,
		MinExpectedWork:           50_000,
		SerialRetryThreshold:      0.30,
		ParallelRetryThreshold:    0.10,
		ProbeInterval:             512,
		MaxProbeInterval:          512,
		ProbeBackoff:              FixedProbeBackoff,
		TimingImprovement:         0.10,
		TimingSmoothing:           0.25,
		MaxTargetSamples:          1024,
		PredictOverheadPerTx:      20_000,
		MaxPredictionEntries:      512,
		MaxPredictedSlotsPerEntry: 128,
		PredictSampleInterval:     16,
		PredictMinSlotPhases:      6,
	}
}

type SelectorStats struct {
	HasPriorBlock          bool
	HasParallelSample      bool
	TransactionCount       int
	ExpectedWork           uint64
	RetryVerdict           RetryVerdict
	BlocksSinceParallel    int
	CurrentProbeInterval   int
	SerialNSPerGas         float64
	ParallelNSPerGas       float64
	SerialTimingSamples    uint64
	ParallelTimingSamples  uint64
	BlocksSinceTimingProbe int
}

// SelectMode is deliberately pure: it uses only the supplied block estimate,
// retry verdict, and configuration, and returns the decision and its rationale.
func SelectMode(stats SelectorStats, config GearConfig) (ExecutionMode, string) {
	if config.Policy == PredictPolicy {
		return ModeSerial, "predict policy requires per-transaction prediction stats"
	}
	if config.Policy == TimingBasedPolicy {
		return selectTimingMode(stats, config)
	}
	if !stats.HasPriorBlock {
		return ModeSerial, "first block; collect a gas baseline"
	}
	if stats.TransactionCount < config.MinTransactions {
		return ModeSerial, "block is below the minimum transaction count"
	}
	if stats.ExpectedWork < config.MinExpectedWork {
		return ModeSerial, "estimated work is below the parallel minimum"
	}

	probeInterval := stats.CurrentProbeInterval
	if probeInterval <= 0 {
		probeInterval = config.ProbeInterval
	}
	switch stats.RetryVerdict {
	case RetryPreferSerial:
		if stats.BlocksSinceParallel >= probeInterval {
			return ModeParallel, "periodic parallel probe after serial verdict"
		}
		return ModeSerial, "recent retry rate favors serial"
	case RetryPreferParallel:
		return ModeParallel, "recent retry rate favors parallel"
	default:
		if !stats.HasParallelSample {
			return ModeParallel, "initial parallel probe after serial baseline"
		}
		return ModeSerial, "unknown retry verdict after probe; default to serial"
	}
}

func selectTimingMode(stats SelectorStats, config GearConfig) (ExecutionMode, string) {
	if !stats.HasPriorBlock {
		return ModeSerial, "first block; collect serial timing baseline"
	}
	if stats.TransactionCount < config.MinTransactions {
		return ModeSerial, "block is below the minimum transaction count"
	}
	if stats.SerialTimingSamples == 0 {
		return ModeSerial, "collect serial timing baseline"
	}
	if stats.ParallelTimingSamples == 0 {
		return ModeParallel, "initial parallel timing probe"
	}

	preferred := ModeSerial
	if stats.ParallelNSPerGas <= stats.SerialNSPerGas*(1-config.TimingImprovement) {
		preferred = ModeParallel
	}
	if stats.BlocksSinceTimingProbe >= effectiveProbeInterval(stats, config) {
		if preferred == ModeParallel {
			return ModeSerial, "periodic serial timing probe"
		}
		return ModeParallel, "periodic parallel timing probe"
	}
	if preferred == ModeParallel {
		return ModeParallel, "parallel is at least the configured margin faster"
	}
	return ModeSerial, "parallel has not cleared the configured timing margin"
}

func effectiveProbeInterval(stats SelectorStats, config GearConfig) int {
	if stats.CurrentProbeInterval > 0 {
		return stats.CurrentProbeInterval
	}
	return config.ProbeInterval
}

func validateGearConfig(config GearConfig) error {
	switch {
	case config.Policy != RetryBasedPolicy && config.Policy != TimingBasedPolicy && config.Policy != PredictPolicy:
		return fmt.Errorf("unknown gear policy %d", config.Policy)
	case config.Workers <= 0:
		return fmt.Errorf("worker count must be positive")
	case config.MinTransactions < 0:
		return fmt.Errorf("minimum transaction count cannot be negative")
	case config.SerialRetryThreshold < config.ParallelRetryThreshold:
		return fmt.Errorf("serial retry threshold must be greater than or equal to parallel retry threshold")
	case config.ParallelRetryThreshold < 0 || math.IsNaN(config.ParallelRetryThreshold) || math.IsInf(config.ParallelRetryThreshold, 0):
		return fmt.Errorf("parallel retry threshold must be finite and non-negative")
	case config.SerialRetryThreshold < 0 || math.IsNaN(config.SerialRetryThreshold) || math.IsInf(config.SerialRetryThreshold, 0):
		return fmt.Errorf("serial retry threshold must be finite and non-negative")
	case config.ProbeInterval <= 0:
		return fmt.Errorf("probe interval must be positive")
	case config.ProbeBackoff != FixedProbeBackoff && config.ProbeBackoff != ExponentialProbeBackoff:
		return fmt.Errorf("unknown probe backoff policy %d", config.ProbeBackoff)
	case config.ProbeBackoff == ExponentialProbeBackoff && config.MaxProbeInterval < config.ProbeInterval:
		return fmt.Errorf("maximum probe interval must be at least the initial interval")
	case config.Policy == TimingBasedPolicy && (config.TimingImprovement < 0 || config.TimingImprovement >= 1 || math.IsNaN(config.TimingImprovement) || math.IsInf(config.TimingImprovement, 0)):
		return fmt.Errorf("timing improvement threshold must be finite and in [0, 1)")
	case config.Policy == TimingBasedPolicy && (config.TimingSmoothing <= 0 || config.TimingSmoothing > 1 || math.IsNaN(config.TimingSmoothing) || math.IsInf(config.TimingSmoothing, 0)):
		return fmt.Errorf("timing smoothing must be finite and in (0, 1]")
	case config.Policy == PredictPolicy && config.PredictOverheadPerTx < 0:
		return fmt.Errorf("predict overhead per transaction cannot be negative")
	case config.Policy == PredictPolicy && config.MaxPredictionEntries <= 0:
		return fmt.Errorf("maximum prediction entries must be positive")
	case config.Policy == PredictPolicy && config.MaxPredictedSlotsPerEntry <= 0:
		return fmt.Errorf("maximum predicted slots per entry must be positive")
	case config.Policy == PredictPolicy && config.PredictSampleInterval <= 0:
		return fmt.Errorf("predict sample interval must be positive")
	case config.Policy == PredictPolicy && config.PredictMinSlotPhases <= 0:
		return fmt.Errorf("minimum prediction slot phases must be positive")
	case config.MaxTargetSamples <= 0:
		return fmt.Errorf("maximum target sample count must be positive")
	default:
		return nil
	}
}

type gasObservation struct {
	total uint64
	count uint64
}

type GearStick struct {
	config GearConfig
	logger *slog.Logger

	hasPriorBlock          bool
	averageGasPerTx        uint64
	gasByTarget            map[storage.Address]uint64
	positiveGasSamples     int
	gasObservations        map[storage.Address]gasObservation
	targetOrder            []storage.Address
	targetCursor           int
	retryVerdict           RetryVerdict
	hasParallelSample      bool
	blocksSinceParallel    int
	currentProbeInterval   int
	parallelBlocks         int
	serialNSPerGas         float64
	parallelNSPerGas       float64
	serialTimingSamples    uint64
	parallelTimingSamples  uint64
	blocksSinceTimingProbe int
	timingPreferredMode    ExecutionMode
	predictions            map[predictionKey]*predictionEntry
	predictionOrder        []predictionKey
	predictionCursor       int
	predictPlans           []predictedTransaction
	predictCodeByAddress   map[storage.Address][]byte
	predictCodeKnown       map[storage.Address]bool
	predictCodeHashByAddr  map[storage.Address][32]byte
	predictCodeHashKnown   map[storage.Address]bool
	predictChains          map[storage.StateAccess]uint64
	predictGroups          map[predictionGroup]int
	predictCallOffsets     map[predictionKey]uint64
	predictObservedSlots   map[storage.Word]struct{}
	predictUpdatedEntries  map[predictionKey]*predictionEntry
	predictBlockNumber     uint64
	plainTransferAverageNS uint64
	plainTransferSamples   uint64
	plainCallCount         uint64
}

func NewGearStick(config GearConfig, logger *slog.Logger) (*GearStick, error) {
	if err := validateGearConfig(config); err != nil {
		return nil, err
	}
	gear := &GearStick{
		config:               config,
		logger:               logger,
		gasByTarget:          make(map[storage.Address]uint64, config.MaxTargetSamples),
		gasObservations:      make(map[storage.Address]gasObservation, config.MaxTargetSamples),
		targetOrder:          make([]storage.Address, 0, config.MaxTargetSamples),
		currentProbeInterval: config.ProbeInterval,
	}
	if config.Policy == PredictPolicy {
		gear.predictions = make(map[predictionKey]*predictionEntry, config.MaxPredictionEntries)
		gear.predictionOrder = make([]predictionKey, 0, config.MaxPredictionEntries)
		gear.predictCodeByAddress = make(map[storage.Address][]byte)
		gear.predictCodeKnown = make(map[storage.Address]bool)
		gear.predictCodeHashByAddr = make(map[storage.Address][32]byte)
		gear.predictCodeHashKnown = make(map[storage.Address]bool)
		gear.predictChains = make(map[storage.StateAccess]uint64)
		gear.predictGroups = make(map[predictionGroup]int)
		gear.predictCallOffsets = make(map[predictionKey]uint64)
		gear.predictObservedSlots = make(map[storage.Word]struct{})
		gear.predictUpdatedEntries = make(map[predictionKey]*predictionEntry)
	}
	return gear, nil
}

func (gear *GearStick) ExecuteBlock(state storage.JournaledState, transactions []core.Transaction) (*BlockResult, error) {
	if gear == nil {
		return nil, fmt.Errorf("gear stick cannot be nil")
	}
	if gear.config.Policy == PredictPolicy {
		return gear.executePredictBlock(state, transactions)
	}
	var expectedWork uint64
	if gear.config.Policy == RetryBasedPolicy && (gear.averageGasPerTx > 0 || gear.positiveGasSamples > 0) {
		expectedWork = estimateExpectedWork(transactions, gear.averageGasPerTx, gear.gasByTarget)
	}
	stats := SelectorStats{
		HasPriorBlock:          gear.hasPriorBlock,
		TransactionCount:       len(transactions),
		ExpectedWork:           expectedWork,
		RetryVerdict:           gear.retryVerdict,
		BlocksSinceParallel:    gear.blocksSinceParallel,
		CurrentProbeInterval:   gear.currentProbeInterval,
		HasParallelSample:      gear.hasParallelSample,
		SerialNSPerGas:         gear.serialNSPerGas,
		ParallelNSPerGas:       gear.parallelNSPerGas,
		SerialTimingSamples:    gear.serialTimingSamples,
		ParallelTimingSamples:  gear.parallelTimingSamples,
		BlocksSinceTimingProbe: gear.blocksSinceTimingProbe,
	}
	mode, reason := SelectMode(stats, gear.config)
	if gear.logger != nil {
		gear.logger.Info("selected block execution mode", "mode", mode.String(), "reason", reason,
			"transactions", len(transactions), "expected_work", expectedWork,
			"retry_verdict", gear.retryVerdict, "blocks_since_parallel", gear.blocksSinceParallel,
			"probe_interval", gear.currentProbeInterval)
	}

	started := time.Time{}
	if gear.config.Policy == TimingBasedPolicy {
		started = time.Now()
	}
	var result *BlockResult
	var err error
	switch mode {
	case ModeSerial:
		result, err = executeSerialBlock(state, transactions)
	case ModeParallel:
		result, err = ExecuteBlock(state, transactions, gear.config.Workers)
	default:
		return nil, fmt.Errorf("selector returned unsupported mode %s", mode)
	}
	if err != nil {
		return nil, err
	}

	if gear.config.Policy == TimingBasedPolicy {
		gear.updateTimingHistory(mode, result, time.Since(started))
	} else {
		gear.updateHistory(mode, transactions, result)
	}
	if mode == ModeParallel {
		gear.parallelBlocks++
	}
	return result, nil
}

func estimateExpectedWork(
	transactions []core.Transaction,
	averageGasPerTx uint64,
	gasByTarget map[storage.Address]uint64,
) uint64 {
	if averageGasPerTx == 0 && len(gasByTarget) == 0 {
		return 0
	}
	var total uint64
	for _, tx := range transactions {
		estimate := averageGasPerTx
		if gas, found := gasByTarget[transactionWorkTarget(tx)]; found {
			estimate = gas
		}
		if tx.GasLimit < estimate {
			estimate = tx.GasLimit
		}
		if math.MaxUint64-total < estimate {
			return math.MaxUint64
		}
		total += estimate
	}
	return total
}

func transactionWorkTarget(tx core.Transaction) storage.Address {
	if tx.To != nil {
		return *tx.To
	}
	return utils.CreateAddress(tx.From, tx.Nonce)
}

func (gear *GearStick) updateHistory(mode ExecutionMode, transactions []core.Transaction, result *BlockResult) {
	var totalGas uint64
	for _, transaction := range result.Transactions {
		if transaction != nil {
			if math.MaxUint64-totalGas < transaction.GasUsed {
				totalGas = math.MaxUint64
			} else {
				totalGas += transaction.GasUsed
			}
		}
	}
	if len(transactions) > 0 {
		previouslyEstimatedWork := gear.averageGasPerTx > 0 || gear.positiveGasSamples > 0
		gear.averageGasPerTx = totalGas / uint64(len(transactions))
		if totalGas > 0 || previouslyEstimatedWork {
			gear.updateTargetGasSamples(transactions, result.Transactions, totalGas)
		}
	}
	gear.hasPriorBlock = true
	if gear.config.Policy == TimingBasedPolicy {
		return
	}

	if mode == ModeParallel {
		gear.hasParallelSample = true
		if len(transactions) == 0 {
			gear.blocksSinceParallel = 0
			return
		}
		previousVerdict := gear.retryVerdict
		var retries uint64
		for _, count := range result.Reexecutions {
			if math.MaxUint64-retries < count {
				retries = math.MaxUint64
			} else {
				retries += count
			}
		}
		rate := float64(retries) / float64(len(transactions))
		switch {
		case rate > gear.config.SerialRetryThreshold:
			gear.retryVerdict = RetryPreferSerial
			if gear.config.ProbeBackoff == ExponentialProbeBackoff && previousVerdict == RetryPreferSerial {
				if gear.currentProbeInterval >= gear.config.MaxProbeInterval-gear.currentProbeInterval {
					gear.currentProbeInterval = gear.config.MaxProbeInterval
				} else {
					gear.currentProbeInterval *= 2
				}
			}
		case rate < gear.config.ParallelRetryThreshold:
			gear.retryVerdict = RetryPreferParallel
			gear.currentProbeInterval = gear.config.ProbeInterval
		}
		gear.blocksSinceParallel = 0
		if gear.logger != nil {
			gear.logger.Info("parallel block retry sample", "retries", retries, "transactions", len(transactions),
				"retry_rate", rate, "retry_verdict", gear.retryVerdict,
				"probe_interval", gear.currentProbeInterval)
		}
		return
	}
	gear.blocksSinceParallel++
}

func (gear *GearStick) updateTimingHistory(mode ExecutionMode, result *BlockResult, elapsed time.Duration) {
	gear.hasPriorBlock = true
	// ProcessTransaction reports execution gas without the transaction intrinsic cost.
	const intrinsicGasPerTransaction = uint64(21_000)
	var totalGas uint64
	for _, transaction := range result.Transactions {
		if transaction == nil {
			continue
		}
		gas := transaction.GasUsed + intrinsicGasPerTransaction
		if gas < transaction.GasUsed || math.MaxUint64-totalGas < gas {
			totalGas = math.MaxUint64
		} else {
			totalGas += gas
		}
	}
	if totalGas == 0 || elapsed <= 0 {
		return
	}
	sample := float64(elapsed.Nanoseconds()) / float64(totalGas)
	previouslyHadBoth := gear.serialTimingSamples > 0 && gear.parallelTimingSamples > 0
	preferredBefore := preferredTimingMode(gear.serialNSPerGas, gear.parallelNSPerGas,
		gear.serialTimingSamples, gear.parallelTimingSamples, gear.config.TimingImprovement)

	if mode == ModeSerial {
		gear.serialNSPerGas = updateMovingAverage(gear.serialNSPerGas, sample, gear.serialTimingSamples, gear.config.TimingSmoothing)
		gear.serialTimingSamples++
	} else {
		gear.parallelNSPerGas = updateMovingAverage(gear.parallelNSPerGas, sample, gear.parallelTimingSamples, gear.config.TimingSmoothing)
		gear.parallelTimingSamples++
	}

	preferredAfter := preferredTimingMode(gear.serialNSPerGas, gear.parallelNSPerGas,
		gear.serialTimingSamples, gear.parallelTimingSamples, gear.config.TimingImprovement)
	if !previouslyHadBoth {
		gear.timingPreferredMode = preferredAfter
		gear.blocksSinceTimingProbe = 0
		return
	}

	wasProbe := mode != preferredBefore
	if preferredAfter != preferredBefore {
		gear.currentProbeInterval = gear.config.ProbeInterval
		gear.blocksSinceTimingProbe = 0
	} else if wasProbe {
		if gear.config.ProbeBackoff == ExponentialProbeBackoff {
			if gear.currentProbeInterval >= gear.config.MaxProbeInterval-gear.currentProbeInterval {
				gear.currentProbeInterval = gear.config.MaxProbeInterval
			} else {
				gear.currentProbeInterval *= 2
			}
		}
		gear.blocksSinceTimingProbe = 0
	} else {
		gear.blocksSinceTimingProbe++
	}
	gear.timingPreferredMode = preferredAfter
}

func updateMovingAverage(current, sample float64, samples uint64, smoothing float64) float64 {
	if samples == 0 {
		return sample
	}
	return current + smoothing*(sample-current)
}

func preferredTimingMode(serialNSPerGas, parallelNSPerGas float64, serialSamples, parallelSamples uint64, improvement float64) ExecutionMode {
	if serialSamples == 0 || parallelSamples == 0 {
		return ModeSerial
	}
	if parallelNSPerGas <= serialNSPerGas*(1-improvement) {
		return ModeParallel
	}
	return ModeSerial
}

func (gear *GearStick) updateTargetGasSamples(transactions []core.Transaction, results []*core.ExecutionResult, totalGas uint64) {
	if len(transactions) == 0 {
		return
	}
	firstTarget := transactionWorkTarget(transactions[0])
	sameTarget := true
	for _, tx := range transactions[1:] {
		if transactionWorkTarget(tx) != firstTarget {
			sameTarget = false
			break
		}
	}
	if sameTarget {
		gear.rememberTargetGas(firstTarget, totalGas/uint64(len(transactions)))
		return
	}
	clear(gear.gasObservations)
	for index, tx := range transactions {
		if index >= len(results) || results[index] == nil {
			continue
		}
		target := transactionWorkTarget(tx)
		observation, seen := gear.gasObservations[target]
		if !seen && len(gear.gasObservations) >= gear.config.MaxTargetSamples {
			continue
		}
		if math.MaxUint64-observation.total < results[index].GasUsed {
			observation.total = math.MaxUint64
		} else {
			observation.total += results[index].GasUsed
		}
		observation.count++
		gear.gasObservations[target] = observation
	}
	for target, observation := range gear.gasObservations {
		gear.rememberTargetGas(target, observation.total/observation.count)
	}
}

func (gear *GearStick) rememberTargetGas(target storage.Address, gas uint64) {
	previous, known := gear.gasByTarget[target]
	if !known {
		if len(gear.targetOrder) < gear.config.MaxTargetSamples {
			gear.targetOrder = append(gear.targetOrder, target)
		} else {
			oldest := gear.targetOrder[gear.targetCursor]
			if gear.gasByTarget[oldest] > 0 {
				gear.positiveGasSamples--
			}
			delete(gear.gasByTarget, oldest)
			gear.targetOrder[gear.targetCursor] = target
			gear.targetCursor = (gear.targetCursor + 1) % len(gear.targetOrder)
		}
	}
	if known && previous > 0 && gas == 0 {
		gear.positiveGasSamples--
	} else if (!known || previous == 0) && gas > 0 {
		gear.positiveGasSamples++
	}
	gear.gasByTarget[target] = gas
}

func executeSerialBlock(state storage.JournaledState, transactions []core.Transaction) (*BlockResult, error) {
	if state == nil {
		return nil, fmt.Errorf("state cannot be nil")
	}
	result := &BlockResult{
		Transactions: make([]*core.ExecutionResult, len(transactions)),
		Reexecutions: make([]uint64, len(transactions)),
	}
	blockSnapshot := state.Snapshot()
	for index, tx := range transactions {
		transactionResult, err := core.ProcessTransaction(state, tx)
		if err != nil {
			if rollbackErr := state.RevertToSnapshot(blockSnapshot); rollbackErr != nil {
				return nil, fmt.Errorf("serial transaction %d failed: %v; rollback block: %w", index, err, rollbackErr)
			}
			return nil, fmt.Errorf("serial transaction %d failed: %w", index, err)
		}
		result.Transactions[index] = transactionResult
	}
	if err := state.CommitSnapshot(blockSnapshot); err != nil {
		return nil, fmt.Errorf("commit serial block state: %w", err)
	}
	return result, nil
}

// ExecuteBlockWithMode is the stateless entry point for the explicit modes.
// Serial mode omits access and conflict diagnostics; auto mode requires
// GearStick so it can retain estimates between blocks.
func ExecuteBlockWithMode(state storage.JournaledState, transactions []core.Transaction, mode ExecutionMode, workers int) (*BlockResult, error) {
	switch mode {
	case ModeSerial:
		return executeSerialBlock(state, transactions)
	case ModeParallel:
		return ExecuteBlock(state, transactions, workers)
	case ModeAuto:
		return nil, fmt.Errorf("auto mode requires a GearStick instance")
	default:
		return nil, fmt.Errorf("unknown execution mode %d", mode)
	}
}

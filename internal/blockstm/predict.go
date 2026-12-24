package blockstm

import (
	"fmt"
	"math"
	"math/bits"
	"time"

	"github.com/shivansh-see-saw07/go-evm/internal/analyzer"
	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/precompile"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type predictionKey struct {
	codeHash [32]byte
	selector [4]byte
}

type predictionGroup struct {
	key     predictionKey
	address storage.Address
}

type predictionSlotPhase struct {
	writerCounts map[storage.Word]uint64
	samples      uint64
	complete     bool
}

type predictionEntry struct {
	averageNS            uint64
	samples              uint64
	slotSamples          uint64
	calls                uint64
	slotCounts           map[storage.Word]uint64
	slotPhases           map[uint32]*predictionSlotPhase
	slotPhasePeriod      uint32
	slotPhaseCoverage    int
	slotIncompletePhases int
	slotsComplete        bool
	pendingCounts        map[storage.Word]uint64
	pendingSamples       uint64
	pendingPhase         uint32
	pendingPeriod        uint32
	pendingComplete      bool
}

type predictedTransaction struct {
	key              predictionKey
	executionAddress storage.Address
	cacheable        bool
	plain            bool
	profile          bool
	trackAccess      bool
	callOffset       uint64
	samplePhase      uint32
	samplePeriod     uint32
	workNS           uint64
}

type PredictStats struct {
	TransactionCount int
	Workers          int
	WorkNS           uint64
	CriticalPathNS   uint64
	UnknownCalls     int
}

type PredictEstimate struct {
	SerialNS   uint64
	ParallelNS uint64
}

// SelectPredictMode is pure: all block measurements are supplied in stats and
// the only configuration input is the worker count and calibrated overhead.
func criticalPathCanChangeDecision(stats PredictStats, config GearConfig) bool {
	if stats.TransactionCount == 0 || stats.UnknownCalls > 0 ||
		stats.TransactionCount < config.MinTransactions || stats.Workers <= 1 ||
		stats.WorkNS == 0 || config.PredictOverheadPerTx < 0 {
		return false
	}

	workers := uint64(stats.Workers)
	minimumParallel := stats.WorkNS / workers
	if stats.WorkNS%workers != 0 {
		minimumParallel++
	}
	overhead := uint64(config.PredictOverheadPerTx)
	n := uint64(stats.TransactionCount)
	if overhead != 0 && n > math.MaxUint64/overhead {
		return false
	}
	minimumParallel = saturatingAdd(minimumParallel, overhead*n)
	threshold := (stats.WorkNS/10)*9 + (stats.WorkNS%10)*9/10
	return minimumParallel <= threshold
}

func SelectPredictMode(stats PredictStats, config GearConfig) (ExecutionMode, string, PredictEstimate) {
	estimate := PredictEstimate{SerialNS: stats.WorkNS}
	switch {
	case stats.TransactionCount == 0:
		return ModeSerial, "empty block", estimate
	case stats.UnknownCalls > 0:
		return ModeSerial, "unknown calls are conservatively assigned to serial", estimate
	case stats.TransactionCount < config.MinTransactions:
		return ModeSerial, "block is below the minimum transaction count", estimate
	case stats.Workers <= 1:
		return ModeSerial, "parallel execution requires multiple workers", estimate
	case stats.WorkNS == 0:
		return ModeSerial, "no cached execution work to parallelize", estimate
	case config.PredictOverheadPerTx < 0:
		return ModeSerial, "negative parallel overhead is invalid", estimate
	}

	workers := uint64(stats.Workers)
	parallelWork := stats.WorkNS / workers
	if stats.WorkNS%workers != 0 {
		parallelWork++
	}
	if stats.CriticalPathNS > parallelWork {
		parallelWork = stats.CriticalPathNS
	}
	overhead := uint64(config.PredictOverheadPerTx)
	n := uint64(stats.TransactionCount)
	if overhead != 0 && n > math.MaxUint64/overhead {
		parallelWork = math.MaxUint64
	} else {
		parallelWork = saturatingAdd(parallelWork, overhead*n)
	}
	estimate.ParallelNS = parallelWork

	// Compare against floor(90% of serial work) without overflowing.
	threshold := (stats.WorkNS/10)*9 + (stats.WorkNS%10)*9/10
	if parallelWork <= threshold {
		return ModeParallel, "predicted parallel time clears the 10% margin", estimate
	}
	return ModeSerial, "predicted parallel time is not 10% below serial", estimate
}

func (gear *GearStick) planPredictBlock(
	state storage.JournaledState,
	transactions []core.Transaction,
) ([]predictedTransaction, PredictStats, error) {
	if cap(gear.predictPlans) < len(transactions) {
		gear.predictPlans = make([]predictedTransaction, len(transactions))
	} else {
		gear.predictPlans = gear.predictPlans[:len(transactions)]
		clear(gear.predictPlans)
	}
	plans := gear.predictPlans
	stats := PredictStats{TransactionCount: len(transactions), Workers: gear.config.Workers}
	codeInfoState, hasCodeInfo := state.(storage.CodeInfoState)
	if !hasCodeInfo {
		clear(gear.predictCodeByAddress)
		clear(gear.predictCodeKnown)
		clear(gear.predictCodeHashByAddr)
		clear(gear.predictCodeHashKnown)
	}
	clear(gear.predictCallOffsets)
	var plainCallsInBlock uint64
	var lastCodeAddress storage.Address
	var lastCodeInfo storage.CodeInfo
	hasLastCodeInfo := false

	for index, tx := range transactions {
		plan := predictedTransaction{}
		var code []byte
		var codeHash [32]byte
		var hasCode bool
		var executionAddress storage.Address
		switch {
		case tx.To == nil:
			// Creation may change code that later transactions in this same block
			// target. Keep such blocks serial until the planner can model that
			// intra-block code transition explicitly.
			stats.UnknownCalls++
			plans[index] = plan
			continue
		case precompile.IsPrecompile(*tx.To):
			stats.UnknownCalls++
			plans[index] = plan
			continue
		default:
			executionAddress = *tx.To
			if hasCodeInfo {
				info := lastCodeInfo
				if !hasLastCodeInfo || executionAddress != lastCodeAddress {
					var err error
					info, err = codeInfoState.GetCodeInfo(executionAddress)
					if err != nil {
						return nil, PredictStats{}, fmt.Errorf("load code info for prediction at transaction %d: %w", index, err)
					}
					lastCodeAddress = executionAddress
					lastCodeInfo = info
					hasLastCodeInfo = true
				}
				codeHash = info.Hash
				hasCode = info.HasCode
			} else {
				if !gear.predictCodeKnown[executionAddress] {
					loaded, err := state.GetCode(executionAddress)
					if err != nil {
						return nil, PredictStats{}, fmt.Errorf("load code for prediction at transaction %d: %w", index, err)
					}
					gear.predictCodeByAddress[executionAddress] = loaded
					gear.predictCodeKnown[executionAddress] = true
				}
				code = gear.predictCodeByAddress[executionAddress]
				hasCode = len(code) > 0
				if hasCode {
					if !gear.predictCodeHashKnown[executionAddress] {
						gear.predictCodeHashByAddr[executionAddress] = storage.CodeHash(code)
						gear.predictCodeHashKnown[executionAddress] = true
					}
					codeHash = gear.predictCodeHashByAddr[executionAddress]
				}
			}
		}

		if !hasCode {
			// Empty-code recipients are the cheap/plain-transfer path; no hash,
			// selector extraction, or prediction-cache lookup is needed.
			plan.plain = true
			plan.workNS = gear.plainTransferAverageNS
			plainCallsInBlock++
			ordinal := saturatingAdd(gear.plainCallCount, plainCallsInBlock)
			plan.profile = (gear.plainTransferSamples == 0 && ordinal == 1) || ordinal%uint64(gear.config.PredictSampleInterval) == 0
			plan.trackAccess = plan.profile
			stats.WorkNS = saturatingAdd(stats.WorkNS, plan.workNS)
			plans[index] = plan
			continue
		}

		plan.key = predictionKey{codeHash: codeHash, selector: calldataSelector(tx.Data)}
		plan.executionAddress = executionAddress
		plan.cacheable = true
		gear.predictCallOffsets[plan.key]++
		plan.callOffset = gear.predictCallOffsets[plan.key]
		plans[index] = plan
	}

	for index := range plans {
		plan := &plans[index]
		if !plan.cacheable {
			continue
		}
		callCount := gear.predictCallOffsets[plan.key]
		period := min(uint64(gear.config.PredictSampleInterval), callCount)
		if period == 0 {
			continue
		}
		plan.samplePeriod = uint32(period)
		plan.samplePhase = uint32(gear.predictBlockNumber % period)
		position := (plan.callOffset - 1 + uint64(plan.samplePhase)) % period
		entry := gear.predictions[plan.key]
		plan.profile = position == 0
		plan.trackAccess = plan.profile
		if entry == nil || entry.samples == 0 || entry.slotPhasePeriod != plan.samplePeriod || !entry.slotsComplete {
			stats.UnknownCalls++
			continue
		}
		plan.workNS = entry.averageNS
		stats.WorkNS = saturatingAdd(stats.WorkNS, plan.workNS)
	}

	if !criticalPathCanChangeDecision(stats, gear.config) {
		return plans, stats, nil
	}

	chains := gear.predictChains
	groups := gear.predictGroups
	clear(chains)
	clear(groups)
	for index, plan := range plans {
		if plan.workNS > 0 {
			tx := transactions[index]
			addPredictCriticalPath(chains, storage.StateAccess{Address: tx.From, Kind: storage.NonceAccess}, plan.workNS, &stats.CriticalPathNS)
			if tx.To != nil && tx.From != *tx.To && tx.Value != (storage.Word{}) {
				addPredictCriticalPath(chains, storage.StateAccess{Address: tx.From, Kind: storage.BalanceAccess}, plan.workNS, &stats.CriticalPathNS)
				addPredictCriticalPath(chains, storage.StateAccess{Address: *tx.To, Kind: storage.BalanceAccess}, plan.workNS, &stats.CriticalPathNS)
			}
		}
		if plan.cacheable && plan.workNS > 0 {
			groups[predictionGroup{key: plan.key, address: plan.executionAddress}]++
		}
	}
	for group, transactionCount := range groups {
		entry := gear.predictions[group.key]
		if entry == nil || entry.slotSamples == 0 {
			continue
		}
		for slot, observedWriters := range entry.slotCounts {
			if observedWriters == 0 {
				continue
			}
			writers := projectedWriterCount(uint64(transactionCount), observedWriters, entry.slotSamples)
			chainWork := saturatingMultiply(writers, entry.averageNS)
			access := storage.StateAccess{Address: group.address, Kind: storage.StorageAccess, Slot: slot}
			chains[access] = saturatingAdd(chains[access], chainWork)
			if chains[access] > stats.CriticalPathNS {
				stats.CriticalPathNS = chains[access]
			}
		}
	}
	return plans, stats, nil
}

func addPredictCriticalPath(chains map[storage.StateAccess]uint64, access storage.StateAccess, work uint64, criticalPath *uint64) {
	chains[access] = saturatingAdd(chains[access], work)
	if chains[access] > *criticalPath {
		*criticalPath = chains[access]
	}
}

func calldataSelector(data []byte) (selector [4]byte) {
	copy(selector[:], data)
	return selector
}

func saturatingAdd(left, right uint64) uint64 {
	if math.MaxUint64-left < right {
		return math.MaxUint64
	}
	return left + right
}

func saturatingMultiply(left, right uint64) uint64 {
	if left != 0 && right > math.MaxUint64/left {
		return math.MaxUint64
	}
	return left * right
}

func projectedWriterCount(transactionCount, observedWriters, samples uint64) uint64 {
	if samples == 0 || transactionCount == 0 || observedWriters == 0 {
		return 0
	}
	whole := transactionCount / samples
	remainder := transactionCount % samples
	projected := saturatingMultiply(whole, observedWriters)
	hi, lo := bits.Mul64(remainder, observedWriters)
	partial, rem := bits.Div64(hi, lo, samples)
	if rem > 0 {
		partial++
	}
	return min(transactionCount, saturatingAdd(projected, partial))
}

func (gear *GearStick) executePredictBlock(
	state storage.JournaledState,
	transactions []core.Transaction,
) (*BlockResult, error) {
	plans, stats, err := gear.planPredictBlock(state, transactions)
	if err != nil {
		return nil, err
	}
	mode, reason, estimate := SelectPredictMode(stats, gear.config)
	if gear.logger != nil {
		knownCalls := stats.TransactionCount - stats.UnknownCalls
		if knownCalls < 0 {
			knownCalls = 0
		}
		overheadNS := saturatingMultiply(
			uint64(stats.TransactionCount), uint64(gear.config.PredictOverheadPerTx),
		)
		gear.logger.Info("selected predicted block execution mode",
			"mode", mode.String(), "reason", reason,
			"transactions", stats.TransactionCount,
			"known_calls", knownCalls, "unknown_calls", stats.UnknownCalls,
			"work_ns", estimate.SerialNS, "critical_path_ns", stats.CriticalPathNS,
			"overhead_ns", overheadNS, "overhead_per_tx_ns", gear.config.PredictOverheadPerTx,
			"parallel_estimate_ns", estimate.ParallelNS)
	}

	var result *BlockResult
	var elapsed []time.Duration
	if mode == ModeParallel {
		result, err = ExecuteBlock(state, transactions, gear.config.Workers)
	} else {
		result, elapsed, err = executePredictSerialBlock(state, transactions, plans)
	}
	if err != nil {
		return nil, err
	}
	gear.updatePredictions(plans, result.Accesses, elapsed)
	if gear.predictBlockNumber < math.MaxUint64 {
		gear.predictBlockNumber++
	}
	gear.hasPriorBlock = true
	if mode == ModeParallel {
		gear.parallelBlocks++
	}
	return result, nil
}

func executePredictSerialBlock(
	state storage.JournaledState,
	transactions []core.Transaction,
	plans []predictedTransaction,
) (*BlockResult, []time.Duration, error) {
	if state == nil {
		return nil, nil, fmt.Errorf("state cannot be nil")
	}
	result := &BlockResult{
		Transactions: make([]*core.ExecutionResult, len(transactions)),
		Accesses:     make([]analyzer.TransactionAccess, len(transactions)),
		Reexecutions: make([]uint64, len(transactions)),
	}
	elapsed := make([]time.Duration, len(transactions))
	blockSnapshot := state.Snapshot()
	for index, tx := range transactions {
		var transactionResult *core.ExecutionResult
		var err error
		trackAccess := plans[index].trackAccess && !plans[index].plain
		if plans[index].profile || trackAccess {
			transactionState := state
			var tracked *storage.WriteTrackingState
			if trackAccess {
				tracked = storage.NewWriteTrackingState(state)
				transactionState = tracked
			}
			var started time.Time
			if plans[index].profile {
				started = time.Now()
			}
			transactionResult, err = core.ProcessTransaction(transactionState, tx)
			if plans[index].profile {
				elapsed[index] = time.Since(started)
			}
			if tracked != nil {
				result.Accesses[index] = analyzer.TransactionAccess{
					Writes: tracked.WriteSet(),
				}
			}
		} else {
			transactionResult, err = core.ProcessTransaction(state, tx)
		}
		if err != nil {
			if rollbackErr := state.RevertToSnapshot(blockSnapshot); rollbackErr != nil {
				return nil, nil, fmt.Errorf("predicted serial transaction %d failed: %v; rollback block: %w", index, err, rollbackErr)
			}
			return nil, nil, fmt.Errorf("predicted serial transaction %d failed: %w", index, err)
		}
		result.Transactions[index] = transactionResult
		result.Accesses[index].Work = transactionResult.GasUsed
	}
	if err := state.CommitSnapshot(blockSnapshot); err != nil {
		return nil, nil, fmt.Errorf("commit predicted serial block state: %w", err)
	}
	return result, elapsed, nil
}

func (gear *GearStick) updatePredictions(
	plans []predictedTransaction,
	accesses []analyzer.TransactionAccess,
	elapsed []time.Duration,
) {
	clear(gear.predictUpdatedEntries)
	for index, plan := range plans {
		if plan.plain {
			if gear.plainCallCount < math.MaxUint64 {
				gear.plainCallCount++
			}
			if plan.profile && index < len(elapsed) && elapsed[index] > 0 {
				gear.addPlainTransferSample(uint64(elapsed[index]))
			}
			continue
		}
		if !plan.cacheable || index >= len(accesses) {
			continue
		}
		entry := gear.predictions[plan.key]
		if entry == nil {
			entry = gear.insertPrediction(plan.key)
		}
		if entry.calls < math.MaxUint64 {
			entry.calls++
		}
		if !plan.profile {
			continue
		}
		if index < len(elapsed) && elapsed[index] > 0 {
			entry.addTime(uint64(elapsed[index]))
		}
		if updatedEntry, updated := gear.predictUpdatedEntries[plan.key]; !updated || updatedEntry != entry {
			clear(entry.pendingCounts)
			entry.pendingSamples = 0
			entry.pendingPhase = plan.samplePhase
			entry.pendingPeriod = plan.samplePeriod
			entry.pendingComplete = true
			gear.predictUpdatedEntries[plan.key] = entry
		}
		if entry.pendingCounts == nil {
			entry.pendingCounts = make(map[storage.Word]uint64, min(gear.config.MaxPredictedSlotsPerEntry, 8))
		}
		if entry.pendingSamples < math.MaxUint64 {
			entry.pendingSamples++
		}
		clear(gear.predictObservedSlots)
		for _, access := range accesses[index].Writes {
			if access.Kind != storage.StorageAccess {
				continue
			}
			if _, duplicate := gear.predictObservedSlots[access.Slot]; duplicate {
				continue
			}
			gear.predictObservedSlots[access.Slot] = struct{}{}
			if _, exists := entry.pendingCounts[access.Slot]; !exists && len(entry.pendingCounts) >= gear.config.MaxPredictedSlotsPerEntry {
				entry.pendingComplete = false
				continue
			}
			if entry.pendingCounts[access.Slot] < math.MaxUint64 {
				entry.pendingCounts[access.Slot]++
			}
		}
	}

	for key, entry := range gear.predictUpdatedEntries {
		if gear.predictions[key] == entry {
			gear.updatePredictionSlotPhase(entry)
		}
	}
}

func (gear *GearStick) updatePredictionSlotPhase(entry *predictionEntry) {
	period := entry.pendingPeriod
	phase := entry.pendingPhase
	if period == 0 || phase >= period {
		return
	}
	if entry.slotPhasePeriod != period {
		resetPredictionSlotHistory(entry)
		entry.slotPhasePeriod = period
	}
	if entry.slotPhases == nil {
		entry.slotPhases = make(map[uint32]*predictionSlotPhase, period)
	}
	previous := entry.slotPhases[phase]
	fullCoverage := entry.slotPhaseCoverage == int(period)
	if fullCoverage && previous != nil && !samePredictionSlotPhase(previous, entry.pendingCounts, entry.pendingSamples, entry.pendingComplete) {
		resetPredictionSlotHistory(entry)
		entry.slotPhasePeriod = period
		entry.slotPhases = make(map[uint32]*predictionSlotPhase, period)
		previous = nil
	}
	if fullCoverage && hasNewPredictionSlot(entry.slotCounts, entry.pendingCounts) {
		resetPredictionSlotHistory(entry)
		entry.slotPhasePeriod = period
		entry.slotPhases = make(map[uint32]*predictionSlotPhase, period)
		previous = nil
	}
	if previous != nil {
		for slot, count := range previous.writerCounts {
			if current := entry.slotCounts[slot]; current <= count {
				delete(entry.slotCounts, slot)
			} else {
				entry.slotCounts[slot] = current - count
			}
		}
		entry.slotSamples -= previous.samples
		if !previous.complete {
			entry.slotIncompletePhases--
		}
	} else {
		entry.slotPhaseCoverage++
	}

	if previous == nil {
		previous = &predictionSlotPhase{
			writerCounts: make(map[storage.Word]uint64, min(gear.config.MaxPredictedSlotsPerEntry, len(entry.pendingCounts))),
		}
		entry.slotPhases[phase] = previous
	} else {
		clear(previous.writerCounts)
	}
	previous.samples = entry.pendingSamples
	previous.complete = entry.pendingComplete
	for slot, count := range entry.pendingCounts {
		if _, exists := entry.slotCounts[slot]; !exists && len(entry.slotCounts) >= gear.config.MaxPredictedSlotsPerEntry {
			previous.complete = false
			continue
		}
		previous.writerCounts[slot] = count
		entry.slotCounts[slot] = saturatingAdd(entry.slotCounts[slot], count)
	}
	entry.slotSamples = saturatingAdd(entry.slotSamples, previous.samples)
	if !previous.complete {
		entry.slotIncompletePhases++
	}
	entry.slotsComplete = entry.slotPhaseCoverage >= min(int(period), gear.config.PredictMinSlotPhases) && entry.slotIncompletePhases == 0
}

func resetPredictionSlotHistory(entry *predictionEntry) {
	clear(entry.slotCounts)
	for _, phase := range entry.slotPhases {
		clear(phase.writerCounts)
	}
	clear(entry.slotPhases)
	entry.slotSamples = 0
	entry.slotPhaseCoverage = 0
	entry.slotIncompletePhases = 0
	entry.slotsComplete = false
}

func samePredictionSlotPhase(previous *predictionSlotPhase, counts map[storage.Word]uint64, samples uint64, complete bool) bool {
	if previous.samples != samples || previous.complete != complete || len(previous.writerCounts) != len(counts) {
		return false
	}
	for slot, count := range counts {
		if previous.writerCounts[slot] != count {
			return false
		}
	}
	return true
}

func hasNewPredictionSlot(current, candidate map[storage.Word]uint64) bool {
	for slot := range candidate {
		if current[slot] == 0 {
			return true
		}
	}
	return false
}

func (gear *GearStick) addPlainTransferSample(sample uint64) {
	if sample == 0 {
		sample = 1
	}
	if gear.plainTransferSamples == 0 {
		gear.plainTransferAverageNS = sample
		gear.plainTransferSamples = 1
		return
	}
	if gear.plainTransferSamples < math.MaxUint64 {
		gear.plainTransferSamples++
	}
	if sample >= gear.plainTransferAverageNS {
		gear.plainTransferAverageNS += (sample - gear.plainTransferAverageNS) / gear.plainTransferSamples
	} else {
		gear.plainTransferAverageNS -= (gear.plainTransferAverageNS - sample) / gear.plainTransferSamples
	}
}

func (entry *predictionEntry) addTime(sample uint64) {
	if sample == 0 {
		sample = 1
	}
	if entry.samples == 0 {
		entry.averageNS = sample
		entry.samples = 1
		return
	}
	if entry.samples < math.MaxUint64 {
		entry.samples++
	}
	if sample >= entry.averageNS {
		entry.averageNS += (sample - entry.averageNS) / entry.samples
	} else {
		entry.averageNS -= (entry.averageNS - sample) / entry.samples
	}
}

func (gear *GearStick) insertPrediction(key predictionKey) *predictionEntry {
	if entry := gear.predictions[key]; entry != nil {
		return entry
	}
	if len(gear.predictions) >= gear.config.MaxPredictionEntries {
		oldest := gear.predictionOrder[gear.predictionCursor]
		delete(gear.predictions, oldest)
		gear.predictionOrder[gear.predictionCursor] = key
		gear.predictionCursor = (gear.predictionCursor + 1) % len(gear.predictionOrder)
	} else {
		gear.predictionOrder = append(gear.predictionOrder, key)
	}
	entry := &predictionEntry{
		slotCounts:    make(map[storage.Word]uint64, min(gear.config.MaxPredictedSlotsPerEntry, 8)),
		slotPhases:    make(map[uint32]*predictionSlotPhase),
		pendingCounts: make(map[storage.Word]uint64, min(gear.config.MaxPredictedSlotsPerEntry, 8)),
	}
	gear.predictions[key] = entry
	return entry
}

func (gear *GearStick) predictionCacheSize() int {
	return len(gear.predictions)
}

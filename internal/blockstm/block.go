package blockstm

import (
	"encoding/binary"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/shivansh-see-saw07/go-evm/internal/analyzer"
	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/mvstore"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
	"github.com/shivansh-see-saw07/go-evm/internal/utils"
)

type BlockResult struct {
	Transactions      []*core.ExecutionResult
	TransactionErrors []error
	Accesses          []analyzer.TransactionAccess
	Conflicts         []analyzer.KeyConflict
	Reexecutions      []uint64
}

type transactionAttempt struct {
	result *core.ExecutionResult
	err    error
	state  *transactionState
	access analyzer.TransactionAccess
}

type executionHooks struct {
	beforeAttempt func(int)
	afterAttempt  func(int)
}

func ExecuteBlock(state storage.JournaledState, transactions []core.Transaction, workerCount int) (*BlockResult, error) {
	return executeBlock(state, transactions, workerCount, nil)
}

func executeBlock(
	state storage.JournaledState,
	transactions []core.Transaction,
	workerCount int,
	hooks *executionHooks,
) (*BlockResult, error) {
	if state == nil {
		return nil, fmt.Errorf("state cannot be nil")
	}
	if workerCount <= 0 {
		return nil, fmt.Errorf("worker count must be positive")
	}

	result := &BlockResult{
		Transactions:      make([]*core.ExecutionResult, len(transactions)),
		TransactionErrors: make([]error, len(transactions)),
		Accesses:          make([]analyzer.TransactionAccess, len(transactions)),
		Reexecutions:      make([]uint64, len(transactions)),
	}
	if len(transactions) == 0 {
		return result, nil
	}

	versions := mvstore.NewStore()
	var sharedWrites map[storage.StateAccess]struct{}
	serialSender := allTransactionsFromSameSender(transactions)
	if !serialSender {
		var err error
		sharedWrites, err = preestimateBlockWrites(versions, transactions)
		if err != nil {
			return nil, err
		}
	}
	attempts := make([]*transactionAttempt, len(transactions))
	executeInitial := func(index int, tx core.Transaction) *transactionAttempt {
		if hooks != nil && hooks.beforeAttempt != nil {
			hooks.beforeAttempt(index)
		}
		attempt := executeTransaction(state, versions, tx, index, 0, sharedWrites)
		if hooks != nil && hooks.afterAttempt != nil {
			hooks.afterAttempt(index)
		}
		return attempt
	}
	if serialSender {
		for index, tx := range transactions {
			attempts[index] = executeInitial(index, tx)
		}
	} else {
		var nextTask atomic.Int64
		var workers sync.WaitGroup
		workerCount = min(workerCount, len(transactions))
		senderWorkers, workerCount := assignSenderWorkers(transactions, workerCount)
		workers.Add(workerCount)
		for worker := 0; worker < workerCount; worker++ {
			go func(worker int) {
				defer workers.Done()
				if senderWorkers != nil {
					for index, tx := range transactions {
						if senderWorkers[tx.From] != worker {
							continue
						}
						attempts[index] = executeInitial(index, tx)
					}
					return
				}
				for {
					index := int(nextTask.Add(1) - 1)
					if index >= len(transactions) {
						return
					}
					attempts[index] = executeInitial(index, transactions[index])
				}
			}(worker)
		}
		workers.Wait()
	}

	for index, tx := range transactions {
		attempt := attempts[index]
		if attempt == nil {
			return nil, fmt.Errorf("transaction %d was not executed", index)
		}
		if hasStaleReads(attempt.state, versions, index) {
			result.Reexecutions[index]++
			versions.RemoveTransactionVersions(index)
			attempt = executeTransaction(state, versions, tx, index, result.Reexecutions[index], sharedWrites)
			if hasStaleReads(attempt.state, versions, index) {
				return nil, fmt.Errorf("transaction %d remained stale after ordered re-execution", index)
			}
		}
		if attempt.result == nil {
			if attempt.err != nil {
				return nil, fmt.Errorf("transaction %d is invalid: %w", index, attempt.err)
			}
			return nil, fmt.Errorf("transaction %d produced no execution result", index)
		}
		result.Transactions[index] = attempt.result
		result.TransactionErrors[index] = attempt.err
		result.Accesses[index] = attempt.access
		attempts[index] = attempt
	}
	result.Conflicts = analyzer.CountConflicts(result.Accesses)

	if err := commitAttempts(state, attempts); err != nil {
		return nil, err
	}
	return result, nil
}

func allTransactionsFromSameSender(transactions []core.Transaction) bool {
	if len(transactions) < 2 {
		return true
	}
	sender := transactions[0].From
	for _, tx := range transactions[1:] {
		if tx.From != sender {
			return false
		}
	}
	return true
}

// assignSenderWorkers keeps repeated senders on one worker so their ordered
// nonce and balance dependencies do not block other workers on estimates.
func assignSenderWorkers(transactions []core.Transaction, workerCount int) (map[storage.Address]int, int) {
	workersBySender := make(map[storage.Address]int, len(transactions))
	nextWorker := 0
	sharedSender := false
	for _, tx := range transactions {
		if _, exists := workersBySender[tx.From]; exists {
			sharedSender = true
			continue
		}
		workersBySender[tx.From] = nextWorker
		nextWorker++
	}
	if !sharedSender {
		return nil, workerCount
	}

	workerCount = min(workerCount, len(workersBySender))
	for sender, worker := range workersBySender {
		workersBySender[sender] = worker % workerCount
	}
	return workersBySender, workerCount
}

func executeTransaction(
	base storage.State,
	versions *mvstore.Store,
	tx core.Transaction,
	index int,
	incarnation uint64,
	sharedWrites map[storage.StateAccess]struct{},
) *transactionAttempt {
	knownWrites := knownTransactionWrites(tx)
	versioned := newTransactionState(base, versions, index, incarnation, knownWrites, sharedWrites)
	if err := markKnownTransactionWrites(versioned, knownWrites, sharedWrites); err != nil {
		for key := range versioned.estimates {
			versions.RemoveEstimate(key, index, incarnation)
		}
		return &transactionAttempt{err: err, state: versioned}
	}
	tracked := storage.NewTrackingState(versioned)
	result, err := core.ProcessTransaction(tracked, tx)
	writes := versioned.writes()
	published := make(map[storage.StateAccess]struct{}, len(writes))
	if result != nil {
		for _, write := range writes {
			var publishErr error
			if write.value.deleted {
				publishErr = versions.Delete(write.key, index, incarnation)
			} else {
				publishErr = versions.Write(write.key, index, incarnation, write.value.value)
			}
			if publishErr != nil {
				if err == nil {
					err = publishErr
				}
				continue
			}
			published[write.key] = struct{}{}
		}
	}
	for key := range versioned.estimates {
		if _, hasVersion := published[key]; !hasVersion {
			versions.RemoveEstimate(key, index, incarnation)
		}
	}

	var work uint64
	if result != nil {
		work = result.GasUsed
	}
	committedWrites := make([]storage.StateAccess, 0, len(published))
	for _, write := range writes {
		if _, exists := published[write.key]; exists {
			committedWrites = append(committedWrites, write.key)
		}
	}
	return &transactionAttempt{
		result: result,
		err:    err,
		state:  versioned,
		access: analyzer.TransactionAccess{
			Reads:  tracked.ReadSet(),
			Writes: committedWrites,
			Work:   work,
		},
	}
}

type estimateRef struct {
	key     storage.StateAccess
	txIndex int
}

func preestimateBlockWrites(
	versions *mvstore.Store,
	transactions []core.Transaction,
) (map[storage.StateAccess]struct{}, error) {
	writeCounts := make(map[storage.StateAccess]int)
	for _, tx := range transactions {
		keys := knownTransactionWrites(tx)
		for _, key := range keys.keys[:keys.count] {
			writeCounts[key]++
		}
	}

	sharedWrites := make(map[storage.StateAccess]struct{})
	for key, count := range writeCounts {
		if count > 1 {
			sharedWrites[key] = struct{}{}
		}
	}

	var installed []estimateRef
	for txIndex, tx := range transactions {
		keys := knownTransactionWrites(tx)
		for _, key := range keys.keys[:keys.count] {
			if _, shared := sharedWrites[key]; !shared {
				continue
			}
			if err := versions.MarkEstimate(key, txIndex, 0); err != nil {
				for _, estimate := range installed {
					versions.RemoveEstimate(estimate.key, estimate.txIndex, 0)
				}
				return nil, fmt.Errorf("estimate writes for transaction %d: %w", txIndex, err)
			}
			installed = append(installed, estimateRef{key: key, txIndex: txIndex})
		}
	}
	return sharedWrites, nil
}

func markKnownTransactionWrites(
	state *transactionState,
	keys knownWriteSet,
	sharedWrites map[storage.StateAccess]struct{},
) error {
	for _, key := range keys.keys[:keys.count] {
		if _, shared := sharedWrites[key]; !shared {
			continue
		}
		if err := state.markEstimate(key); err != nil {
			return err
		}
	}
	return nil
}

type knownWriteSet struct {
	keys  [5]storage.StateAccess
	count int
}

func (set knownWriteSet) contains(key storage.StateAccess) bool {
	for _, existing := range set.keys[:set.count] {
		if existing == key {
			return true
		}
	}
	return false
}

func (set *knownWriteSet) add(key storage.StateAccess) {
	for _, existing := range set.keys[:set.count] {
		if existing == key {
			return
		}
	}
	set.keys[set.count] = key
	set.count++
}

func knownTransactionWrites(tx core.Transaction) knownWriteSet {
	var keys knownWriteSet
	keys.add(storage.StateAccess{Address: tx.From, Kind: storage.NonceAccess})
	var target storage.Address
	if tx.To != nil {
		target = *tx.To
	} else {
		target = utils.CreateAddress(tx.From, tx.Nonce)
		keys.add(storage.StateAccess{Address: target, Kind: storage.NonceAccess})
		keys.add(storage.StateAccess{Address: target, Kind: storage.CodeAccess})
	}
	if tx.Value != (storage.Word{}) && tx.From != target {
		keys.add(storage.StateAccess{Address: tx.From, Kind: storage.BalanceAccess})
		keys.add(storage.StateAccess{Address: target, Kind: storage.BalanceAccess})
	}
	return keys
}

func hasStaleReads(state *transactionState, versions *mvstore.Store, txIndex int) bool {
	for key, observed := range state.observedReads() {
		latest, found := versions.Read(key, txIndex)
		if !found {
			if !observed.base {
				return true
			}
			continue
		}
		if observed.base || observed.txIndex != latest.TxIndex || observed.incarnation != latest.Incarnation {
			return true
		}
	}
	return false
}

func commitAttempts(state storage.JournaledState, attempts []*transactionAttempt) error {
	snapshot := state.Snapshot()
	for index, attempt := range attempts {
		for _, write := range attempt.state.writes() {
			if err := applyWrite(state, write); err != nil {
				if rollbackErr := state.RevertToSnapshot(snapshot); rollbackErr != nil {
					return fmt.Errorf("apply transaction %d writes: %v; rollback block: %w", index, err, rollbackErr)
				}
				return fmt.Errorf("apply transaction %d writes: %w", index, err)
			}
		}
	}
	if err := state.CommitSnapshot(snapshot); err != nil {
		return fmt.Errorf("commit block state: %w", err)
	}
	return nil
}

func applyWrite(state storage.JournaledState, write writeEntry) error {
	if write.value.deleted {
		switch write.key.Kind {
		case storage.StorageAccess:
			return state.SetStorage(write.key.Address, write.key.Slot, storage.Word{})
		case storage.CodeAccess:
			return state.SetCode(write.key.Address, nil)
		case storage.BalanceAccess:
			return state.SetBalance(write.key.Address, storage.Word{})
		case storage.NonceAccess:
			return state.SetNonce(write.key.Address, 0)
		}
	}

	switch write.key.Kind {
	case storage.StorageAccess:
		value, err := wordValue(write.value.value)
		if err != nil {
			return err
		}
		return state.SetStorage(write.key.Address, write.key.Slot, value)
	case storage.CodeAccess:
		return state.SetCode(write.key.Address, write.value.value)
	case storage.BalanceAccess:
		value, err := wordValue(write.value.value)
		if err != nil {
			return err
		}
		return state.SetBalance(write.key.Address, value)
	case storage.NonceAccess:
		if len(write.value.value) != 8 {
			return fmt.Errorf("nonce value has %d bytes, want 8", len(write.value.value))
		}
		return state.SetNonce(write.key.Address, binary.BigEndian.Uint64(write.value.value))
	default:
		return fmt.Errorf("unknown state access kind %d", write.key.Kind)
	}
}

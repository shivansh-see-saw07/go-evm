package blockstm

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/analyzer"
	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/mvstore"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestExecuteBlockOrdersTransactionsFromSameSender(t *testing.T) {
	state := storage.NewMemoryState()
	sender := storage.Address{19: 1}
	firstRecipient := storage.Address{19: 2}
	secondRecipient := storage.Address{19: 3}
	if err := state.SetBalance(sender, storage.Word{31: 100}); err != nil {
		t.Fatal(err)
	}

	result, err := ExecuteBlock(state, []core.Transaction{
		{From: sender, To: &firstRecipient, Nonce: 0, Value: storage.Word{31: 10}, GasLimit: 30_000},
		{From: sender, To: &secondRecipient, Nonce: 1, Value: storage.Word{31: 15}, GasLimit: 30_000},
	}, 2)
	if err != nil {
		t.Fatalf("ExecuteBlock returned an error: %v", err)
	}
	for index, count := range result.Reexecutions {
		if count != 0 {
			t.Fatalf("transaction %d re-executed %d times despite preinstalled estimates", index, count)
		}
	}
	nonceKey := storage.StateAccess{Address: sender, Kind: storage.NonceAccess}
	var nonceConflict *analyzer.KeyConflict
	for i := range result.Conflicts {
		if result.Conflicts[i].Access == nonceKey {
			nonceConflict = &result.Conflicts[i]
			break
		}
	}
	if nonceConflict == nil || nonceConflict.TransactionCount != 2 || nonceConflict.ConflictPairs != 1 {
		t.Fatalf("sender nonce conflict = %+v, want two transactions and one pair", nonceConflict)
	}

	assertBalance(t, state, sender, 75)
	assertBalance(t, state, firstRecipient, 10)
	assertBalance(t, state, secondRecipient, 15)
	assertNonce(t, state, sender, 2)
}

func TestExecuteBlockSameSenderErrorDoesNotCommitEarlierTransactions(t *testing.T) {
	state := storage.NewMemoryState()
	sender := storage.Address{19: 41}
	firstRecipient := storage.Address{19: 42}
	secondRecipient := storage.Address{19: 43}
	if err := state.SetBalance(sender, storage.Word{31: 50}); err != nil {
		t.Fatal(err)
	}

	_, err := ExecuteBlock(state, []core.Transaction{
		{From: sender, To: &firstRecipient, Nonce: 0, Value: storage.Word{31: 5}, GasLimit: 30_000},
		{From: sender, To: &secondRecipient, Nonce: 2, Value: storage.Word{31: 7}, GasLimit: 30_000},
	}, 4)
	if err == nil {
		t.Fatal("ExecuteBlock succeeded with a later invalid sender nonce")
	}
	assertBalance(t, state, sender, 50)
	assertBalance(t, state, firstRecipient, 0)
	assertBalance(t, state, secondRecipient, 0)
	assertNonce(t, state, sender, 0)
}

func TestExecuteBlockKeepsNonceButRevertsFailedExecutionWrites(t *testing.T) {
	state := storage.NewMemoryState()
	sender := storage.Address{19: 1}
	contract := storage.Address{19: 32}
	recipient := storage.Address{19: 33}
	slot := storage.Word{31: 1}
	if err := state.SetBalance(sender, storage.Word{31: 100}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(contract, []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpRevert,
	}); err != nil {
		t.Fatal(err)
	}

	result, err := ExecuteBlock(state, []core.Transaction{
		{From: sender, To: &contract, Nonce: 0, Value: storage.Word{31: 10}, GasLimit: 30_000},
		{From: sender, To: &recipient, Nonce: 1, Value: storage.Word{31: 5}, GasLimit: 30_000},
	}, 2)
	if err != nil {
		t.Fatalf("ExecuteBlock returned an error: %v", err)
	}
	if !result.Transactions[0].Reverted {
		t.Fatal("first transaction did not report its reverted execution")
	}
	if len(result.Accesses[0].Writes) != 1 || result.Accesses[0].Writes[0].Kind != storage.NonceAccess {
		t.Fatalf("reverted transaction committed write set = %+v, want only sender nonce", result.Accesses[0].Writes)
	}

	assertBalance(t, state, sender, 95)
	assertBalance(t, state, contract, 0)
	assertBalance(t, state, recipient, 5)
	assertNonce(t, state, sender, 2)
	stored, err := state.GetStorage(contract, slot)
	if err != nil {
		t.Fatal(err)
	}
	if stored != (storage.Word{}) {
		t.Fatalf("reverted transaction left storage value %x", stored)
	}
}

func TestHasStaleReadsDetectsAChangedBaseValue(t *testing.T) {
	base := storage.NewMemoryState()
	versions := mvstore.NewStore()
	address := storage.Address{19: 7}
	key := storage.StateAccess{Address: address, Kind: storage.BalanceAccess}
	transaction := newTransactionState(base, versions, 1, 0, knownWriteSet{}, nil)

	if _, err := transaction.GetBalance(address); err != nil {
		t.Fatal(err)
	}
	value := storage.Word{31: 9}
	if err := versions.Write(key, 0, 0, value[:]); err != nil {
		t.Fatal(err)
	}
	if !hasStaleReads(transaction, versions, 1) {
		t.Fatal("read of base state was not marked stale after an earlier transaction wrote")
	}
}

func TestPreestimateBlockWritesOnlyMarksSharedKeys(t *testing.T) {
	store := mvstore.NewStore()
	sender := storage.Address{19: 11}
	firstRecipient := storage.Address{19: 12}
	secondRecipient := storage.Address{19: 13}
	transactions := []core.Transaction{
		{From: sender, To: &firstRecipient, Nonce: 0, Value: storage.Word{31: 1}},
		{From: sender, To: &secondRecipient, Nonce: 1, Value: storage.Word{31: 1}},
	}

	sharedWrites, err := preestimateBlockWrites(store, transactions)
	if err != nil {
		t.Fatal(err)
	}
	nonceKey := storage.StateAccess{Address: sender, Kind: storage.NonceAccess}
	balanceKey := storage.StateAccess{Address: sender, Kind: storage.BalanceAccess}
	if len(sharedWrites) != 2 {
		t.Fatalf("shared write-key count = %d, want 2: %+v", len(sharedWrites), sharedWrites)
	}
	if _, exists := sharedWrites[nonceKey]; !exists {
		t.Fatal("sender nonce was not identified as shared")
	}
	if _, exists := sharedWrites[balanceKey]; !exists {
		t.Fatal("sender balance was not identified as shared")
	}
	for txIndex := range transactions {
		if versions := store.Versions(nonceKey); len(versions) != 2 || !versions[txIndex].Estimate {
			t.Fatalf("nonce estimates = %+v, want estimate from both transactions", versions)
		}
	}
	for _, recipient := range []storage.Address{firstRecipient, secondRecipient} {
		key := storage.StateAccess{Address: recipient, Kind: storage.BalanceAccess}
		if versions := store.Versions(key); len(versions) != 0 {
			t.Fatalf("unique recipient balance unexpectedly estimated: %+v", versions)
		}
	}
}

func TestAssignSenderWorkersKeepsRepeatedSendersTogether(t *testing.T) {
	firstSender := storage.Address{19: 31}
	secondSender := storage.Address{19: 32}
	transactions := []core.Transaction{
		{From: firstSender},
		{From: secondSender},
		{From: firstSender},
		{From: secondSender},
	}

	workersBySender, workerCount := assignSenderWorkers(transactions, 4)
	if workersBySender == nil {
		t.Fatal("repeated senders did not receive ordered worker assignments")
	}
	if workerCount != 2 {
		t.Fatalf("worker count = %d, want one worker per sender", workerCount)
	}
	if workersBySender[firstSender] == workersBySender[secondSender] {
		t.Fatalf("distinct senders assigned to the same worker: %+v", workersBySender)
	}
	for index, tx := range transactions {
		if workersBySender[tx.From] < 0 || workersBySender[tx.From] >= workerCount {
			t.Fatalf("transaction %d assigned to invalid worker %d", index, workersBySender[tx.From])
		}
	}

	independent := []core.Transaction{{From: firstSender}, {From: secondSender}}
	workersBySender, workerCount = assignSenderWorkers(independent, 2)
	if workersBySender != nil || workerCount != 2 {
		t.Fatalf("unique senders changed the existing worker pool: assignments=%v workers=%d", workersBySender, workerCount)
	}
}

func TestTransactionStateEstimatesOnlySharedKnownWrites(t *testing.T) {
	store := mvstore.NewStore()
	uniqueKey := storage.StateAccess{Address: storage.Address{19: 21}, Kind: storage.BalanceAccess}
	dynamicKey := storage.StateAccess{Address: storage.Address{19: 22}, Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}
	var knownWrites knownWriteSet
	knownWrites.add(uniqueKey)
	transaction := newTransactionState(storage.NewMemoryState(), store, 1, 0, knownWrites, nil)

	if err := transaction.set(uniqueKey, []byte{1}); err != nil {
		t.Fatal(err)
	}
	if versions := store.Versions(uniqueKey); len(versions) != 0 {
		t.Fatalf("unique known write unexpectedly estimated: %+v", versions)
	}

	if err := transaction.set(dynamicKey, []byte{2}); err != nil {
		t.Fatal(err)
	}
	versions := store.Versions(dynamicKey)
	if len(versions) != 1 || !versions[0].Estimate || versions[0].TxIndex != 1 {
		t.Fatalf("unknown dynamic write estimate = %+v, want estimate from transaction 1", versions)
	}
}

func assertBalance(t *testing.T, state storage.State, address storage.Address, want byte) {
	t.Helper()
	balance, err := state.GetBalance(address)
	if err != nil {
		t.Fatal(err)
	}
	if balance != (storage.Word{31: want}) {
		t.Fatalf("balance for %x = %x, want %d", address, balance, want)
	}
}

func assertNonce(t *testing.T, state storage.State, address storage.Address, want uint64) {
	t.Helper()
	nonce, err := state.GetNonce(address)
	if err != nil {
		t.Fatal(err)
	}
	if nonce != want {
		t.Fatalf("nonce for %x = %d, want %d", address, nonce, want)
	}
}

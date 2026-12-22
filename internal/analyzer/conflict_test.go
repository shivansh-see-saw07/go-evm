package analyzer

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestCountConflictsTracksDistinctPairsPerKey(t *testing.T) {
	address := storage.Address{19: 1}
	firstKey := storage.StateAccess{
		Address: address,
		Kind:    storage.StorageAccess,
		Slot:    storage.Word{31: 1},
	}
	secondKey := storage.StateAccess{
		Address: address,
		Kind:    storage.StorageAccess,
		Slot:    storage.Word{31: 2},
	}

	conflicts := CountConflicts([]TransactionAccess{
		{Writes: []storage.StateAccess{firstKey, secondKey}},
		{Reads: []storage.StateAccess{firstKey, firstKey}, Writes: []storage.StateAccess{firstKey}},
		{Reads: []storage.StateAccess{firstKey, secondKey}},
		{Writes: []storage.StateAccess{firstKey}},
		{Reads: []storage.StateAccess{{Address: address, Kind: storage.BalanceAccess}}},
	})

	if len(conflicts) != 2 {
		t.Fatalf("conflict key count = %d, want 2: %+v", len(conflicts), conflicts)
	}
	if conflicts[0].Access != firstKey || conflicts[0].TransactionCount != 4 || conflicts[0].ConflictPairs != 4 {
		t.Fatalf("first-key conflict = %+v, want four transactions and four pairs", conflicts[0])
	}
	if conflicts[1].Access != secondKey || conflicts[1].TransactionCount != 2 || conflicts[1].ConflictPairs != 1 {
		t.Fatalf("second-key conflict = %+v, want two transactions and one pair", conflicts[1])
	}
}

func TestCountConflictsDeduplicatesReadersBeforeAWrite(t *testing.T) {
	key := storage.StateAccess{Address: storage.Address{19: 3}, Kind: storage.BalanceAccess}
	conflicts := CountConflicts([]TransactionAccess{
		{Reads: []storage.StateAccess{key, key}},
		{Reads: []storage.StateAccess{key, key}},
		{Writes: []storage.StateAccess{key, key}},
	})
	if len(conflicts) != 1 {
		t.Fatalf("conflict key count = %d, want 1: %+v", len(conflicts), conflicts)
	}
	if conflicts[0].TransactionCount != 3 || conflicts[0].ConflictPairs != 2 {
		t.Fatalf("conflict = %+v, want three transactions and two reader pairs", conflicts[0])
	}
}

func TestCountConflictsIgnoresReadOnlySharingAndSelfConflicts(t *testing.T) {
	key := storage.StateAccess{Address: storage.Address{19: 2}, Kind: storage.BalanceAccess}
	if conflicts := CountConflicts([]TransactionAccess{
		{Reads: []storage.StateAccess{key, key}},
		{Reads: []storage.StateAccess{key}},
	}); len(conflicts) != 0 {
		t.Fatalf("read-only sharing produced conflicts: %+v", conflicts)
	}

	if conflicts := CountConflicts([]TransactionAccess{{
		Reads:  []storage.StateAccess{key},
		Writes: []storage.StateAccess{key, key},
	}}); len(conflicts) != 0 {
		t.Fatalf("a transaction conflicted with itself: %+v", conflicts)
	}
}

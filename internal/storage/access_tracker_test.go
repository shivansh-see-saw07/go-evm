package storage

import "testing"

func TestTrackingStateRecordsDeduplicatedAccesses(t *testing.T) {
	state := NewMemoryState()
	tracked := NewTrackingState(state)
	address := Address{19: 1}
	slot := Word{31: 7}

	if _, err := tracked.GetStorage(address, slot); err != nil {
		t.Fatal(err)
	}
	if _, err := tracked.GetStorage(address, slot); err != nil {
		t.Fatal(err)
	}
	if err := tracked.SetStorage(address, slot, Word{31: 9}); err != nil {
		t.Fatal(err)
	}
	if err := tracked.SetStorage(address, slot, Word{31: 9}); err != nil {
		t.Fatal(err)
	}
	if _, err := tracked.GetCode(address); err != nil {
		t.Fatal(err)
	}
	if err := tracked.SetCode(address, []byte{0x01}); err != nil {
		t.Fatal(err)
	}
	if _, err := tracked.GetBalance(address); err != nil {
		t.Fatal(err)
	}
	if err := tracked.SetBalance(address, Word{31: 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := tracked.GetNonce(address); err != nil {
		t.Fatal(err)
	}
	if err := tracked.SetNonce(address, 2); err != nil {
		t.Fatal(err)
	}

	reads := tracked.ReadSet()
	writes := tracked.WriteSet()
	if len(reads) != 4 || len(writes) != 4 {
		t.Fatalf("read/write set sizes = %d/%d, want 4/4", len(reads), len(writes))
	}
	for _, kind := range []AccessKind{StorageAccess, CodeAccess, BalanceAccess, NonceAccess} {
		if !containsAccess(reads, StateAccess{Address: address, Kind: kind, Slot: slotForKind(kind, slot)}) {
			t.Errorf("read set is missing access kind %d: %v", kind, reads)
		}
		if !containsAccess(writes, StateAccess{Address: address, Kind: kind, Slot: slotForKind(kind, slot)}) {
			t.Errorf("write set is missing access kind %d: %v", kind, writes)
		}
	}
}

func TestTrackingStateDelegatesSnapshotsAndRetainsAttemptedWrites(t *testing.T) {
	state := NewMemoryState()
	tracked := NewTrackingState(state)
	address := Address{19: 1}
	slot := Word{31: 2}
	snapshot := tracked.Snapshot()

	if err := tracked.SetStorage(address, slot, Word{31: 8}); err != nil {
		t.Fatal(err)
	}
	if err := tracked.RevertToSnapshot(snapshot); err != nil {
		t.Fatal(err)
	}
	value, err := state.GetStorage(address, slot)
	if err != nil {
		t.Fatal(err)
	}
	if value != (Word{}) {
		t.Fatalf("storage after revert = %v, want zero", value)
	}
	if !containsAccess(tracked.WriteSet(), StateAccess{Address: address, Kind: StorageAccess, Slot: slot}) {
		t.Fatal("write set lost an attempted write when the state snapshot reverted")
	}
}

func containsAccess(accesses []StateAccess, want StateAccess) bool {
	for _, access := range accesses {
		if access == want {
			return true
		}
	}
	return false
}

func slotForKind(kind AccessKind, storageSlot Word) Word {
	if kind == StorageAccess {
		return storageSlot
	}
	return Word{}
}

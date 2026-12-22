package core

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestProcessTransactionRecordsReadAndWriteSets(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	to := storage.Address{19: 32}
	readSlot := storage.Word{31: 1}
	writeSlot := storage.Word{31: 2}
	if err := state.SetBalance(from, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetStorage(to, readSlot, storage.Word{31: 42}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(to, []byte{
		opcodes.OpPush1, 1,
		opcodes.OpSload,
		opcodes.OpPush1, 2,
		opcodes.OpSstore,
	}); err != nil {
		t.Fatal(err)
	}

	tracked := storage.NewTrackingState(state)
	_, err := ProcessTransaction(tracked, Transaction{
		From: from, To: &to, Nonce: 0, GasLimit: 30_000,
	})
	if err != nil {
		t.Fatalf("ProcessTransaction returned error: %v", err)
	}

	wantReads := []storage.StateAccess{
		{Address: from, Kind: storage.NonceAccess},
		{Address: from, Kind: storage.BalanceAccess},
		{Address: to, Kind: storage.CodeAccess},
		{Address: to, Kind: storage.StorageAccess, Slot: readSlot},
	}
	wantWrites := []storage.StateAccess{
		{Address: from, Kind: storage.NonceAccess},
		{Address: to, Kind: storage.StorageAccess, Slot: writeSlot},
	}
	for _, want := range wantReads {
		if !hasStateAccess(tracked.ReadSet(), want) {
			t.Errorf("read set is missing %+v: %v", want, tracked.ReadSet())
		}
	}
	for _, want := range wantWrites {
		if !hasStateAccess(tracked.WriteSet(), want) {
			t.Errorf("write set is missing %+v: %v", want, tracked.WriteSet())
		}
	}
	if len(tracked.ReadSet()) != len(wantReads) || len(tracked.WriteSet()) != len(wantWrites) {
		t.Fatalf("read/write set sizes = %d/%d, want %d/%d", len(tracked.ReadSet()), len(tracked.WriteSet()), len(wantReads), len(wantWrites))
	}
}

func hasStateAccess(accesses []storage.StateAccess, want storage.StateAccess) bool {
	for _, access := range accesses {
		if access == want {
			return true
		}
	}
	return false
}

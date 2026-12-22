package mvstore

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestReadSelectsLatestEarlierTransactionVersion(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{
		Address: storage.Address{19: 1},
		Kind:    storage.StorageAccess,
		Slot:    storage.Word{31: 7},
	}
	if err := store.Write(key, 0, 0, []byte("tx0")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(key, 1, 0, []byte("attempt0")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(key, 1, 1, []byte("attempt1")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(key, 3, 0, []byte("future")); err != nil {
		t.Fatal(err)
	}

	if _, found := store.Read(key, 0); found {
		t.Fatal("transaction zero saw a version from itself or a later transaction")
	}
	tests := []struct {
		name    string
		txIndex int
		want    string
	}{
		{name: "transaction one sees transaction zero", txIndex: 1, want: "tx0"},
		{name: "transaction two sees latest incarnation of transaction one", txIndex: 2, want: "attempt1"},
		{name: "transaction two does not see transaction three", txIndex: 2, want: "attempt1"},
		{name: "transaction four sees transaction three", txIndex: 4, want: "future"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, found := store.Read(key, test.txIndex)
			if !found {
				t.Fatal("Read did not find a visible version")
			}
			if string(got.Value) != test.want {
				t.Fatalf("value = %q, want %q", got.Value, test.want)
			}
		})
	}
}

func TestWriteReplacesSameVersionAndKeepsVersionsOrdered(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 3}, Kind: storage.BalanceAccess}
	for _, write := range []struct {
		txIndex int
		inc     uint64
		value   string
	}{
		{txIndex: 4, inc: 0, value: "four"},
		{txIndex: 1, inc: 0, value: "one"},
		{txIndex: 4, inc: 2, value: "retry"},
		{txIndex: 4, inc: 0, value: "four-updated"},
	} {
		if err := store.Write(key, write.txIndex, write.inc, []byte(write.value)); err != nil {
			t.Fatal(err)
		}
	}

	versions := store.Versions(key)
	if len(versions) != 3 {
		t.Fatalf("version count = %d, want 3", len(versions))
	}
	if versions[0].TxIndex != 1 || versions[1].TxIndex != 4 || versions[1].Incarnation != 0 || versions[2].TxIndex != 4 || versions[2].Incarnation != 2 {
		t.Fatalf("versions are not sorted by transaction and incarnation: %+v", versions)
	}
	if string(versions[1].Value) != "four-updated" {
		t.Fatalf("replaced value = %q, want four-updated", versions[1].Value)
	}
}

func TestDeleteCreatesVisibleTombstone(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 4}, Kind: storage.CodeAccess}
	if err := store.Write(key, 0, 0, []byte{0x60, 0x01}); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(key, 2, 0); err != nil {
		t.Fatal(err)
	}

	beforeDelete, found := store.Read(key, 1)
	if !found || beforeDelete.Deleted || !reflect.DeepEqual(beforeDelete.Value, []byte{0x60, 0x01}) {
		t.Fatalf("version before delete = %+v, found=%v", beforeDelete, found)
	}
	afterDelete, found := store.Read(key, 3)
	if !found || !afterDelete.Deleted {
		t.Fatalf("version after delete = %+v, found=%v; want tombstone", afterDelete, found)
	}
}

func TestReadWaitsForEstimateAndReceivesPublishedVersion(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 9}, Kind: storage.NonceAccess}
	if err := store.MarkEstimate(key, 0, 0); err != nil {
		t.Fatal(err)
	}
	versions := store.Versions(key)
	if len(versions) != 1 || !versions[0].Estimate {
		t.Fatalf("versions = %+v, want one estimate", versions)
	}

	type readResult struct {
		version Version
		found   bool
	}
	readDone := make(chan readResult, 1)
	go func() {
		version, found := store.Read(key, 1)
		readDone <- readResult{version: version, found: found}
	}()

	if err := store.Write(key, 0, 0, []byte("resolved")); err != nil {
		t.Fatal(err)
	}
	select {
	case result := <-readDone:
		if !result.found || result.version.Estimate || string(result.version.Value) != "resolved" {
			t.Fatalf("read result = %+v, found=%v; want resolved value", result.version, result.found)
		}
	case <-time.After(time.Second):
		t.Fatal("reader remained blocked after estimate was resolved")
	}
}

func TestRemoveEstimateReleasesReaderToEarlierVersion(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 10}, Kind: storage.BalanceAccess}
	if err := store.Write(key, 0, 0, []byte("earlier")); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkEstimate(key, 1, 0); err != nil {
		t.Fatal(err)
	}

	readDone := make(chan Version, 1)
	go func() {
		version, _ := store.Read(key, 2)
		readDone <- version
	}()
	if !store.RemoveEstimate(key, 1, 0) {
		t.Fatal("RemoveEstimate did not remove the active marker")
	}
	select {
	case version := <-readDone:
		if version.TxIndex != 0 || string(version.Value) != "earlier" {
			t.Fatalf("read after estimate removal = %+v, want earlier version", version)
		}
	case <-time.After(time.Second):
		t.Fatal("reader remained blocked after estimate was removed")
	}
}

func TestRemoveTransactionVersionsDropsObsoleteAttemptWrites(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 8}, Kind: storage.BalanceAccess}
	if err := store.Write(key, 0, 0, []byte("earlier")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(key, 1, 0, []byte("obsolete")); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(key, 1, 1, []byte("retry")); err != nil {
		t.Fatal(err)
	}

	store.RemoveTransactionVersions(1)
	version, found := store.Read(key, 2)
	if !found || string(version.Value) != "earlier" {
		t.Fatalf("visible version after removal = %+v, found=%v; want earlier version", version, found)
	}
	if versions := store.Versions(key); len(versions) != 1 || versions[0].TxIndex != 0 {
		t.Fatalf("remaining versions = %+v, want only transaction zero", versions)
	}
}

func TestRemoveTransactionVersionsPreservesOtherTransactionsAcrossKeys(t *testing.T) {
	store := NewStore()
	keyA := storage.StateAccess{Address: storage.Address{19: 81}, Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}
	keyB := storage.StateAccess{Address: storage.Address{19: 81}, Kind: storage.StorageAccess, Slot: storage.Word{31: 2}}
	for _, write := range []struct {
		key     storage.StateAccess
		txIndex int
		inc     uint64
		value   string
	}{
		{key: keyA, txIndex: 0, value: "zero"},
		{key: keyA, txIndex: 1, value: "obsolete"},
		{key: keyA, txIndex: 1, inc: 1, value: "retry"},
		{key: keyA, txIndex: 2, value: "two"},
		{key: keyB, txIndex: 1, value: "obsolete-b"},
		{key: keyB, txIndex: 3, value: "three"},
	} {
		if err := store.Write(write.key, write.txIndex, write.inc, []byte(write.value)); err != nil {
			t.Fatal(err)
		}
	}

	store.RemoveTransactionVersions(1)

	if got := store.Versions(keyA); len(got) != 2 || got[0].TxIndex != 0 || got[1].TxIndex != 2 {
		t.Fatalf("key A versions after removal = %+v, want tx 0 and tx 2", got)
	}
	if got := store.Versions(keyB); len(got) != 1 || got[0].TxIndex != 3 {
		t.Fatalf("key B versions after removal = %+v, want only tx 3", got)
	}
}

func TestRemoveTransactionVersionsRemovesEstimatesAndReleasesReaders(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 82}, Kind: storage.StorageAccess, Slot: storage.Word{31: 1}}
	if err := store.Write(key, 0, 0, []byte("earlier")); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkEstimate(key, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkEstimate(key, 2, 0); err != nil {
		t.Fatal(err)
	}

	readDone := make(chan Version, 1)
	go func() {
		version, _ := store.Read(key, 2)
		readDone <- version
	}()
	waiterID := versionID{key: key, txIndex: 1, incarnation: 0}
	waiterTicker := time.NewTicker(time.Millisecond)
	defer waiterTicker.Stop()
	waiterTimeout := time.NewTimer(time.Second)
	defer waiterTimeout.Stop()
	for {
		shard := store.shardFor(key)
		shard.mu.RLock()
		waiterRegistered := shard.waiters[waiterID] != nil
		shard.mu.RUnlock()
		if waiterRegistered {
			break
		}
		select {
		case <-waiterTicker.C:
		case <-waiterTimeout.C:
			t.Fatal("reader did not register as an estimate waiter")
		}
	}
	store.RemoveTransactionVersions(1)

	select {
	case version := <-readDone:
		if version.TxIndex != 0 || version.Estimate || string(version.Value) != "earlier" {
			t.Fatalf("read after estimate cleanup = %+v, want tx 0's value", version)
		}
	case <-time.After(time.Second):
		t.Fatal("reader remained blocked after transaction estimate removal")
	}
	for _, version := range store.Versions(key) {
		if version.TxIndex == 1 {
			t.Fatalf("transaction one's estimate remained after removal: %+v", version)
		}
	}
}

func TestRemoveTransactionVersionsTracksMoreThanInlineKeys(t *testing.T) {
	store := NewStore()
	keys := make([]storage.StateAccess, 7)
	for index := range keys {
		keys[index] = storage.StateAccess{
			Address: storage.Address{19: 84},
			Kind:    storage.StorageAccess,
			Slot:    storage.Word{31: byte(index + 1)},
		}
		if err := store.Write(keys[index], 4, 0, []byte{byte(index)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Write(keys[0], 4, 1, []byte("retry")); err != nil {
		t.Fatal(err)
	}

	store.RemoveTransactionVersions(4)

	for _, key := range keys {
		if versions := store.Versions(key); len(versions) != 0 {
			t.Fatalf("versions for key %+v after removal = %+v, want none", key, versions)
		}
	}
}

func TestRemoveTransactionVersionsTwiceIsSafe(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 83}, Kind: storage.BalanceAccess}
	if err := store.Write(key, 1, 0, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkEstimate(key, 1, 1); err != nil {
		t.Fatal(err)
	}

	store.RemoveTransactionVersions(1)
	store.RemoveTransactionVersions(1)

	if got := store.Versions(key); len(got) != 0 {
		t.Fatalf("versions after repeated removal = %+v, want none", got)
	}
}

func TestStoreCopiesValuesAndRejectsNegativeTransactionIndexes(t *testing.T) {
	store := NewStore()
	key := storage.StateAccess{Address: storage.Address{19: 5}, Kind: storage.StorageAccess}
	input := []byte{0x01, 0x02}
	if err := store.Write(key, 0, 0, input); err != nil {
		t.Fatal(err)
	}
	input[0] = 0xFF

	version, found := store.Read(key, 1)
	if !found || !reflect.DeepEqual(version.Value, []byte{0x01, 0x02}) {
		t.Fatalf("stored value = %x, found=%v", version.Value, found)
	}
	version.Value[0] = 0xEE
	again, _ := store.Read(key, 1)
	if !reflect.DeepEqual(again.Value, []byte{0x01, 0x02}) {
		t.Fatalf("read result mutated stored value: %x", again.Value)
	}

	if err := store.Write(key, -1, 0, nil); !errors.Is(err, ErrInvalidTransactionIndex) {
		t.Fatalf("negative-index error = %v, want ErrInvalidTransactionIndex", err)
	}
	if _, found := store.Read(key, -1); found {
		t.Fatal("Read found a version for a negative transaction index")
	}
}

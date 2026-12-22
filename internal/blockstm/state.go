package blockstm

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"

	"github.com/shivansh-see-saw07/go-evm/internal/mvstore"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type versionRef struct {
	base        bool
	txIndex     int
	incarnation uint64
}

type localValue struct {
	value   []byte
	deleted bool
}

type writeEntry struct {
	key   storage.StateAccess
	value localValue
}

type transactionState struct {
	base         storage.State
	versions     *mvstore.Store
	txIndex      int
	incarnation  uint64
	knownWrites  knownWriteSet
	sharedWrites map[storage.StateAccess]struct{}
	local        map[storage.StateAccess]localValue
	estimates    map[storage.StateAccess]struct{}
	observed     map[storage.StateAccess]versionRef
	journal      []func()
	snapshots    []snapshotMark
	nextSnapshot storage.SnapshotID
}

type snapshotMark struct {
	id         storage.SnapshotID
	journalLen int
}

func newTransactionState(
	base storage.State,
	versions *mvstore.Store,
	txIndex int,
	incarnation uint64,
	knownWrites knownWriteSet,
	sharedWrites map[storage.StateAccess]struct{},
) *transactionState {
	return &transactionState{
		base:         base,
		versions:     versions,
		txIndex:      txIndex,
		incarnation:  incarnation,
		knownWrites:  knownWrites,
		sharedWrites: sharedWrites,
		local:        make(map[storage.StateAccess]localValue),
		estimates:    make(map[storage.StateAccess]struct{}),
		observed:     make(map[storage.StateAccess]versionRef),
	}
}

func (s *transactionState) GetStorage(address storage.Address, slot storage.Word) (storage.Word, error) {
	key := storage.StateAccess{Address: address, Kind: storage.StorageAccess, Slot: slot}
	value, found := s.lookup(key)
	if found {
		if value.deleted {
			return storage.Word{}, nil
		}
		return wordValue(value.value)
	}
	return s.base.GetStorage(address, slot)
}

func (s *transactionState) SetStorage(address storage.Address, slot storage.Word, value storage.Word) error {
	key := storage.StateAccess{Address: address, Kind: storage.StorageAccess, Slot: slot}
	return s.set(key, value[:])
}

func (s *transactionState) GetCode(address storage.Address) ([]byte, error) {
	key := storage.StateAccess{Address: address, Kind: storage.CodeAccess}
	value, found := s.lookup(key)
	if found {
		if value.deleted {
			return nil, nil
		}
		return cloneValue(value.value), nil
	}
	return s.base.GetCode(address)
}

func (s *transactionState) SetCode(address storage.Address, code []byte) error {
	return s.set(storage.StateAccess{Address: address, Kind: storage.CodeAccess}, code)
}

func (s *transactionState) GetBalance(address storage.Address) (storage.Word, error) {
	key := storage.StateAccess{Address: address, Kind: storage.BalanceAccess}
	value, found := s.lookup(key)
	if found {
		if value.deleted {
			return storage.Word{}, nil
		}
		return wordValue(value.value)
	}
	return s.base.GetBalance(address)
}

func (s *transactionState) SetBalance(address storage.Address, balance storage.Word) error {
	return s.set(storage.StateAccess{Address: address, Kind: storage.BalanceAccess}, balance[:])
}

func (s *transactionState) GetNonce(address storage.Address) (uint64, error) {
	key := storage.StateAccess{Address: address, Kind: storage.NonceAccess}
	value, found := s.lookup(key)
	if found {
		if value.deleted {
			return 0, nil
		}
		if len(value.value) != 8 {
			return 0, fmt.Errorf("nonce version has %d bytes, want 8", len(value.value))
		}
		return binary.BigEndian.Uint64(value.value), nil
	}
	return s.base.GetNonce(address)
}

func (s *transactionState) SetNonce(address storage.Address, nonce uint64) error {
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], nonce)
	return s.set(storage.StateAccess{Address: address, Kind: storage.NonceAccess}, encoded[:])
}

func (s *transactionState) lookup(key storage.StateAccess) (localValue, bool) {
	if value, ok := s.local[key]; ok {
		return localValue{value: cloneValue(value.value), deleted: value.deleted}, true
	}
	if version, ok := s.versions.Read(key, s.txIndex); ok {
		s.recordObserved(key, versionRef{txIndex: version.TxIndex, incarnation: version.Incarnation})
		return localValue{value: version.Value, deleted: version.Deleted}, true
	}
	s.recordObserved(key, versionRef{base: true})
	return localValue{}, false
}

func (s *transactionState) recordObserved(key storage.StateAccess, source versionRef) {
	if _, exists := s.observed[key]; !exists {
		s.observed[key] = source
	}
}

func (s *transactionState) markEstimate(key storage.StateAccess) error {
	if _, exists := s.estimates[key]; exists {
		return nil
	}
	if err := s.versions.MarkEstimate(key, s.txIndex, s.incarnation); err != nil {
		return err
	}
	s.estimates[key] = struct{}{}
	return nil
}

func (s *transactionState) set(key storage.StateAccess, value []byte) error {
	shouldEstimate := true
	if s.knownWrites.contains(key) {
		_, shouldEstimate = s.sharedWrites[key]
	}
	if shouldEstimate {
		if err := s.markEstimate(key); err != nil {
			return err
		}
	}
	if len(s.snapshots) > 0 {
		previous, existed := s.local[key]
		previous.value = cloneValue(previous.value)
		s.journal = append(s.journal, func() {
			if existed {
				s.local[key] = previous
			} else {
				delete(s.local, key)
			}
		})
	}
	s.local[key] = localValue{value: cloneValue(value)}
	return nil
}

func (s *transactionState) Snapshot() storage.SnapshotID {
	s.nextSnapshot++
	id := s.nextSnapshot
	s.snapshots = append(s.snapshots, snapshotMark{id: id, journalLen: len(s.journal)})
	return id
}

func (s *transactionState) RevertToSnapshot(id storage.SnapshotID) error {
	index := s.snapshotIndex(id)
	if index < 0 {
		return fmt.Errorf("unknown or inactive snapshot %d", id)
	}
	mark := s.snapshots[index]
	for i := len(s.journal) - 1; i >= mark.journalLen; i-- {
		s.journal[i]()
	}
	s.journal = s.journal[:mark.journalLen]
	s.snapshots = s.snapshots[:index]
	if len(s.snapshots) == 0 {
		s.journal = nil
	}
	return nil
}

func (s *transactionState) CommitSnapshot(id storage.SnapshotID) error {
	if len(s.snapshots) == 0 || s.snapshots[len(s.snapshots)-1].id != id {
		return fmt.Errorf("snapshot %d is not the active innermost snapshot", id)
	}
	s.snapshots = s.snapshots[:len(s.snapshots)-1]
	if len(s.snapshots) == 0 {
		s.journal = nil
	}
	return nil
}

func (s *transactionState) snapshotIndex(id storage.SnapshotID) int {
	for i := len(s.snapshots) - 1; i >= 0; i-- {
		if s.snapshots[i].id == id {
			return i
		}
	}
	return -1
}

func (s *transactionState) observedReads() map[storage.StateAccess]versionRef {
	reads := make(map[storage.StateAccess]versionRef, len(s.observed))
	for key, version := range s.observed {
		reads[key] = version
	}
	return reads
}

func (s *transactionState) writes() []writeEntry {
	entries := make([]writeEntry, 0, len(s.local))
	for key, value := range s.local {
		entries = append(entries, writeEntry{
			key:   key,
			value: localValue{value: cloneValue(value.value), deleted: value.deleted},
		})
	}
	sort.Slice(entries, func(i, j int) bool {
		if comparison := bytes.Compare(entries[i].key.Address[:], entries[j].key.Address[:]); comparison != 0 {
			return comparison < 0
		}
		if entries[i].key.Kind != entries[j].key.Kind {
			return entries[i].key.Kind < entries[j].key.Kind
		}
		return bytes.Compare(entries[i].key.Slot[:], entries[j].key.Slot[:]) < 0
	})
	return entries
}

func wordValue(value []byte) (storage.Word, error) {
	var word storage.Word
	if len(value) != len(word) {
		return word, fmt.Errorf("word version has %d bytes, want %d", len(value), len(word))
	}
	copy(word[:], value)
	return word, nil
}

func cloneValue(value []byte) []byte {
	return append([]byte(nil), value...)
}

var _ storage.JournaledState = (*transactionState)(nil)

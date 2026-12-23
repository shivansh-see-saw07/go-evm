package storage

import (
	"fmt"

	"golang.org/x/crypto/sha3"
)

type Address [20]byte
type Word [32]byte

type State interface {
	GetStorage(address Address, key Word) (Word, error)
	SetStorage(address Address, key Word, value Word) error
	// account level setup
	GetCode(address Address) ([]byte, error)
	SetCode(address Address, code []byte) error
	GetBalance(address Address) (Word, error)
	SetBalance(address Address, balance Word) error
	GetNonce(address Address) (uint64, error)
	SetNonce(address Address, nonce uint64) error
}

type SnapshotID uint64

type JournaledState interface {
	State
	Snapshot() SnapshotID
	RevertToSnapshot(id SnapshotID) error
	CommitSnapshot(id SnapshotID) error
}

type CodeInfo struct {
	Hash    [32]byte
	HasCode bool
}

type CodeInfoState interface {
	GetCodeInfo(address Address) (CodeInfo, error)
}

func CodeHash(code []byte) [32]byte {
	hash := sha3.NewLegacyKeccak256()
	_, _ = hash.Write(code)
	var result [32]byte
	hash.Sum(result[:0])
	return result
}

type snapshotMark struct {
	id         SnapshotID
	journalLen int
}

type storageLocation struct { /*maps the contract address and the slot key, becasue 2 contracts can use the same key */
	address Address
	key     Word
}
type MemoryState struct {
	values     map[storageLocation]Word
	codes      map[Address][]byte
	codeHashes map[Address][32]byte
	balances   map[Address]Word
	nonces     map[Address]uint64

	journal      []func()
	snapshots    []snapshotMark
	nextSnapshot SnapshotID
}

func NewMemoryState() *MemoryState {
	return &MemoryState{
		values:     make(map[storageLocation]Word),
		codes:      make(map[Address][]byte),
		codeHashes: make(map[Address][32]byte),
		balances:   make(map[Address]Word),
		nonces:     make(map[Address]uint64),
	}
}
func (s *MemoryState) GetStorage(address Address, key Word) (Word, error) {
	location := storageLocation{address: address, key: key}
	return s.values[location], nil
}
func (s *MemoryState) SetStorage(address Address, key Word, value Word) error {
	location := storageLocation{address: address, key: key}
	previous, existed := s.values[location]
	s.recordUndo(func() {
		if existed {
			s.values[location] = previous
		} else {
			delete(s.values, location)
		}
	})
	s.values[location] = value
	return nil
}
func (s *MemoryState) GetCode(address Address) ([]byte, error) {
	return append([]byte(nil), s.codes[address]...), nil
}
func (s *MemoryState) GetCodeInfo(address Address) (CodeInfo, error) {
	code := s.codes[address]
	return CodeInfo{Hash: s.codeHashes[address], HasCode: len(code) > 0}, nil
}
func (s *MemoryState) SetCode(address Address, code []byte) error {
	previous, existed := s.codes[address]
	previous = append([]byte(nil), previous...)
	previousHash, hashExisted := s.codeHashes[address]
	s.recordUndo(func() {
		if existed {
			s.codes[address] = previous
		} else {
			delete(s.codes, address)
		}
		if hashExisted {
			s.codeHashes[address] = previousHash
		} else {
			delete(s.codeHashes, address)
		}
	})
	s.codes[address] = append([]byte(nil), code...)
	s.codeHashes[address] = CodeHash(code)
	return nil
}
func (s *MemoryState) GetBalance(address Address) (Word, error) {
	return s.balances[address], nil
}

func (s *MemoryState) SetBalance(address Address, balance Word) error {
	previous, existed := s.balances[address]
	s.recordUndo(func() {
		if existed {
			s.balances[address] = previous
		} else {
			delete(s.balances, address)
		}
	})
	s.balances[address] = balance
	return nil
}
func (s *MemoryState) GetNonce(address Address) (uint64, error) {
	return s.nonces[address], nil
}
func (s *MemoryState) SetNonce(address Address, nonce uint64) error {
	previous, existed := s.nonces[address]
	s.recordUndo(func() {
		if existed {
			s.nonces[address] = previous
		} else {
			delete(s.nonces, address)
		}
	})
	s.nonces[address] = nonce
	return nil
}

func (s *MemoryState) Snapshot() SnapshotID {
	s.nextSnapshot++
	id := s.nextSnapshot
	s.snapshots = append(s.snapshots, snapshotMark{id: id, journalLen: len(s.journal)})
	return id
}

func (s *MemoryState) RevertToSnapshot(id SnapshotID) error {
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

func (s *MemoryState) CommitSnapshot(id SnapshotID) error {
	if len(s.snapshots) == 0 || s.snapshots[len(s.snapshots)-1].id != id {
		return fmt.Errorf("snapshot %d is not the active innermost snapshot", id)
	}

	s.snapshots = s.snapshots[:len(s.snapshots)-1]
	if len(s.snapshots) == 0 {
		s.journal = nil
	}
	return nil
}

func (s *MemoryState) snapshotIndex(id SnapshotID) int {
	for i := len(s.snapshots) - 1; i >= 0; i-- {
		if s.snapshots[i].id == id {
			return i
		}
	}
	return -1
}

func (s *MemoryState) recordUndo(undo func()) {
	if len(s.snapshots) > 0 {
		s.journal = append(s.journal, undo)
	}
}

var _ State = (*MemoryState)(nil) /*compile time check that memory state implements state  */
var _ JournaledState = (*MemoryState)(nil)
var _ CodeInfoState = (*MemoryState)(nil)

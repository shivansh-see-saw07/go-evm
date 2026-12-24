package storage

import (
	"bytes"
	"sort"
)

type AccessKind uint8

const (
	StorageAccess AccessKind = iota
	CodeAccess
	BalanceAccess
	NonceAccess
)

type StateAccess struct {
	Address Address
	Kind    AccessKind
	Slot    Word
}

// TrackingState records distinct state keys accessed through one journaled state.
// It is intended to be owned by one transaction at a time; reverted writes stay
// in the set so conflict analysis remains conservative.
type TrackingState struct {
	JournaledState
	reads  map[StateAccess]struct{}
	writes map[StateAccess]struct{}
}

func NewTrackingState(state JournaledState) *TrackingState {
	return &TrackingState{
		JournaledState: state,
		reads:          make(map[StateAccess]struct{}),
		writes:         make(map[StateAccess]struct{}),
	}
}

// WriteTrackingState records writes without allocating or updating a read set.
// It is intended for consumers that only need write information, such as the
// predictor's sampled storage-slot history.
type WriteTrackingState struct {
	JournaledState
	writes map[StateAccess]struct{}
}

func NewWriteTrackingState(state JournaledState) *WriteTrackingState {
	return &WriteTrackingState{
		JournaledState: state,
		writes:         make(map[StateAccess]struct{}),
	}
}

func (s *WriteTrackingState) GetStorage(address Address, slot Word) (Word, error) {
	return s.JournaledState.GetStorage(address, slot)
}

func (s *WriteTrackingState) GetCode(address Address) ([]byte, error) {
	return s.JournaledState.GetCode(address)
}

func (s *WriteTrackingState) GetBalance(address Address) (Word, error) {
	return s.JournaledState.GetBalance(address)
}

func (s *WriteTrackingState) GetNonce(address Address) (uint64, error) {
	return s.JournaledState.GetNonce(address)
}

func (s *WriteTrackingState) SetStorage(address Address, slot Word, value Word) error {
	s.recordWrite(StateAccess{Address: address, Kind: StorageAccess, Slot: slot})
	return s.JournaledState.SetStorage(address, slot, value)
}

func (s *WriteTrackingState) SetCode(address Address, code []byte) error {
	s.recordWrite(StateAccess{Address: address, Kind: CodeAccess})
	return s.JournaledState.SetCode(address, code)
}

func (s *WriteTrackingState) SetBalance(address Address, balance Word) error {
	s.recordWrite(StateAccess{Address: address, Kind: BalanceAccess})
	return s.JournaledState.SetBalance(address, balance)
}

func (s *WriteTrackingState) SetNonce(address Address, nonce uint64) error {
	s.recordWrite(StateAccess{Address: address, Kind: NonceAccess})
	return s.JournaledState.SetNonce(address, nonce)
}

// WriteSet returns a sorted copy of the distinct keys written so far.
func (s *WriteTrackingState) WriteSet() []StateAccess {
	return sortedAccesses(s.writes)
}

func (s *WriteTrackingState) recordWrite(access StateAccess) {
	s.writes[access] = struct{}{}
}

func (s *TrackingState) GetStorage(address Address, slot Word) (Word, error) {
	s.recordRead(StateAccess{Address: address, Kind: StorageAccess, Slot: slot})
	return s.JournaledState.GetStorage(address, slot)
}

func (s *TrackingState) SetStorage(address Address, slot Word, value Word) error {
	s.recordWrite(StateAccess{Address: address, Kind: StorageAccess, Slot: slot})
	return s.JournaledState.SetStorage(address, slot, value)
}

func (s *TrackingState) GetCode(address Address) ([]byte, error) {
	s.recordRead(StateAccess{Address: address, Kind: CodeAccess})
	return s.JournaledState.GetCode(address)
}

func (s *TrackingState) SetCode(address Address, code []byte) error {
	s.recordWrite(StateAccess{Address: address, Kind: CodeAccess})
	return s.JournaledState.SetCode(address, code)
}

func (s *TrackingState) GetBalance(address Address) (Word, error) {
	s.recordRead(StateAccess{Address: address, Kind: BalanceAccess})
	return s.JournaledState.GetBalance(address)
}

func (s *TrackingState) SetBalance(address Address, balance Word) error {
	s.recordWrite(StateAccess{Address: address, Kind: BalanceAccess})
	return s.JournaledState.SetBalance(address, balance)
}

func (s *TrackingState) GetNonce(address Address) (uint64, error) {
	s.recordRead(StateAccess{Address: address, Kind: NonceAccess})
	return s.JournaledState.GetNonce(address)
}

func (s *TrackingState) SetNonce(address Address, nonce uint64) error {
	s.recordWrite(StateAccess{Address: address, Kind: NonceAccess})
	return s.JournaledState.SetNonce(address, nonce)
}

// ReadSet returns a sorted copy of the distinct keys read so far.
func (s *TrackingState) ReadSet() []StateAccess {
	return sortedAccesses(s.reads)
}

// WriteSet returns a sorted copy of the distinct keys written so far.
func (s *TrackingState) WriteSet() []StateAccess {
	return sortedAccesses(s.writes)
}

func (s *TrackingState) recordRead(access StateAccess) {
	s.reads[access] = struct{}{}
}

func (s *TrackingState) recordWrite(access StateAccess) {
	s.writes[access] = struct{}{}
}

func sortedAccesses(accesses map[StateAccess]struct{}) []StateAccess {
	result := make([]StateAccess, 0, len(accesses))
	for access := range accesses {
		result = append(result, access)
	}
	sort.Slice(result, func(i, j int) bool {
		if comparison := bytes.Compare(result[i].Address[:], result[j].Address[:]); comparison != 0 {
			return comparison < 0
		}
		if result[i].Kind != result[j].Kind {
			return result[i].Kind < result[j].Kind
		}
		return bytes.Compare(result[i].Slot[:], result[j].Slot[:]) < 0
	})
	return result
}

var _ JournaledState = (*TrackingState)(nil)
var _ JournaledState = (*WriteTrackingState)(nil)

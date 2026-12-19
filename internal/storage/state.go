package storage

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
type storageLocation struct { /*maps the contract address and the slot key, becasue 2 contracts can use the same key */
	address Address
	key     Word
}
type MemoryState struct {
	values   map[storageLocation]Word
	codes    map[Address][]byte
	balances map[Address]Word
	nonces   map[Address]uint64
}

func NewMemoryState() *MemoryState {
	return &MemoryState{
		values:   make(map[storageLocation]Word),
		codes:    make(map[Address][]byte),
		balances: make(map[Address]Word),
		nonces:   make(map[Address]uint64),
	}
}
func (s *MemoryState) GetStorage(address Address, key Word) (Word, error) {
	location := storageLocation{address: address, key: key}
	return s.values[location], nil
}
func (s *MemoryState) SetStorage(address Address, key Word, value Word) error {
	location := storageLocation{address: address, key: key}
	s.values[location] = value
	return nil
}
func (s *MemoryState) GetCode(address Address) ([]byte, error) {
	return append([]byte(nil), s.codes[address]...), nil
}
func (s *MemoryState) SetCode(address Address, code []byte) error {
	s.codes[address] = append([]byte(nil), code...)
	return nil
}
func (s *MemoryState) GetBalance(address Address) (Word, error) {
	return s.balances[address], nil
}

func (s *MemoryState) SetBalance(address Address, balance Word) error {
	s.balances[address] = balance
	return nil
}
func (s *MemoryState) GetNonce(address Address) (uint64, error) {
	return s.nonces[address], nil
}
func (s *MemoryState) SetNonce(address Address, nonce uint64) error {
	s.nonces[address] = nonce
	return nil
}

var _ State = (*MemoryState)(nil) /*compile time check that memory state implements state  */

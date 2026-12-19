package storage

type Address [20]byte
type Word [32]byte

type State interface {
	GetStorage(address Address, key Word) (Word, error)
	SetStorage(address Address, key Word, value Word) error
}
type storageLocation struct { /*maps the contract address and the slot key, becasue 2 contracts can use the same key */
	address Address
	key     Word
}
type MemoryState struct {
	values map[storageLocation]Word
}

func NewMemoryState() *MemoryState {
	return &MemoryState{
		values: make(map[storageLocation]Word),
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

var _ State = (*MemoryState)(nil) /*compile time check that memory state implements state  */

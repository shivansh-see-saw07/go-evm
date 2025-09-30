package memory

// temporary storage for opcodes like MSTORE, MLOAD, etc.
type Memory struct {
	store []byte
}

func NewMemory() *Memory {
	return &Memory{store: make([]byte, 0)}
}
func (m *Memory) Set(offset, size uint64, value []byte) {
	if size == 0 {
		return
	}
	if uint64(len(m.store)) < offset+size {
		m.store = append(m.store, make([]byte, offset+size-uint64(len(m.store)))...)
	}
	copy(m.store[offset:], value)
}
func (m *Memory) Get(offset, size uint64) []byte {
	if size == 0 {
		return nil
	}
	if uint64(len(m.store)) < offset+size {
		return append(m.store[offset:], make([]byte, offset+size-uint64(len(m.store)))...)
	}
	return m.store[offset : offset+size]
}

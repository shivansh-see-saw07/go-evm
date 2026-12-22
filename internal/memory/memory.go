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
	copy(m.store[offset:offset+size], value)
}

// View returns the portion of a range backed by memory without copying, and
// the number of zero bytes needed to pad it to size. The returned slice aliases
// memory and is only valid for read-only use while memory remains unchanged.
func (m *Memory) View(offset, size uint64) ([]byte, uint64) {
	if size == 0 {
		return nil, 0
	}

	storeLen := uint64(len(m.store))
	if offset >= storeLen {
		return nil, size
	}

	available := min(size, storeLen-offset)
	return m.store[offset : offset+available], size - available
}

func (m *Memory) Get(offset, size uint64) []byte {
	if size == 0 {
		return nil
	}

	storeLen := uint64(len(m.store))

	if offset >= storeLen {
		return make([]byte, size)
	}

	available := storeLen - offset
	if size <= available {
		return m.store[offset : offset+size]
	}

	result := make([]byte, size)
	copy(result, m.store[offset:])
	return result
}

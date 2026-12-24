package memory

import (
	"fmt"
	"math/bits"
)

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

// ExpansionCost returns the incremental EVM memory cost for accessing the
// supplied range. A zero-sized range does not expand memory, regardless of its
// offset.
func (m *Memory) ExpansionCost(offset, size uint64) (uint64, error) {
	newWords, err := wordsForRange(offset, size)
	if err != nil {
		return 0, err
	}
	if newWords == 0 {
		return 0, nil
	}

	currentWords := uint64(len(m.store)) / 32
	if uint64(len(m.store))%32 != 0 {
		currentWords++
	}
	if newWords <= currentWords {
		return 0, nil
	}

	oldCost, err := totalCost(currentWords)
	if err != nil {
		return 0, err
	}
	newCost, err := totalCost(newWords)
	if err != nil {
		return 0, err
	}
	return newCost - oldCost, nil
}

// Expand grows memory to include the range, rounding its size up to a whole
// 32-byte word. Callers should charge ExpansionCost before calling Expand.
func (m *Memory) Expand(offset, size uint64) error {
	words, err := wordsForRange(offset, size)
	if err != nil {
		return err
	}
	if words == 0 {
		return nil
	}
	newSize := words * 32
	if newSize > maxInt() {
		return fmt.Errorf("memory size does not fit int")
	}
	if uint64(len(m.store)) < newSize {
		m.store = append(m.store, make([]byte, int(newSize)-len(m.store))...)
	}
	return nil
}

func wordsForRange(offset, size uint64) (uint64, error) {
	if size == 0 {
		return 0, nil
	}
	if offset > ^uint64(0)-size {
		return 0, fmt.Errorf("memory range overflows uint64")
	}
	end := offset + size
	if end > maxInt() {
		return 0, fmt.Errorf("memory range does not fit int")
	}
	words := end / 32
	if end%32 != 0 {
		words++
	}
	if words > maxInt()/32 {
		return 0, fmt.Errorf("memory size does not fit int")
	}
	return words, nil
}

func totalCost(words uint64) (uint64, error) {
	hi, lo := bits.Mul64(words, words)
	if hi>>9 != 0 {
		return 0, fmt.Errorf("memory expansion gas overflows uint64")
	}
	quadratic := hi<<55 | lo>>9
	if words > (^uint64(0)-quadratic)/3 {
		return 0, fmt.Errorf("memory expansion gas overflows uint64")
	}
	return 3*words + quadratic, nil
}

func maxInt() uint64 {
	return uint64(^uint(0) >> 1)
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

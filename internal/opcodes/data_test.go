package opcodes

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestMStoreAndMLoadRoundTrip(t *testing.T) {
	s := stack.NewStack()
	mem := memory.NewMemory()
	ctx := &ExecutionContext{Stack: s, Memory: mem}

	s.Push(testWordFromBig(big.NewInt(42)))
	s.Push(testWordFromBig(big.NewInt(0)))
	if err := MStore(ctx); err != nil {
		t.Fatalf("MStore returned an error: %v", err)
	}

	s.Push(testWordFromBig(big.NewInt(0)))
	if err := MLoad(ctx); err != nil {
		t.Fatalf("MLoad returned an error: %v", err)
	}
	if got := s.Pop(); got.ToBig().Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("MLOAD result = %v, want 42", got)
	}
}

func TestCallDataLoadReadsAndZeroPadsWord(t *testing.T) {
	s := stack.NewStack()
	ctx := &ExecutionContext{Stack: s, InputData: []byte{0xAA, 0xBB}}
	s.Push(testWordFromBig(big.NewInt(0)))

	if err := CallDataLoad(ctx); err != nil {
		t.Fatalf("CallDataLoad returned an error: %v", err)
	}

	wantBytes := make([]byte, 32)
	wantBytes[0] = 0xAA
	wantBytes[1] = 0xBB
	want := new(big.Int).SetBytes(wantBytes)
	if got := s.Pop(); got.ToBig().Cmp(want) != 0 {
		t.Fatalf("CALLDATALOAD result = %x, want %x", got, want)
	}
}

func TestCallDataCopyZeroPadsPastInput(t *testing.T) {
	s := stack.NewStack()
	mem := memory.NewMemory()
	ctx := &ExecutionContext{Stack: s, Memory: mem, InputData: []byte{0xAA, 0xBB}}

	s.Push(testWordFromBig(big.NewInt(3)))
	s.Push(testWordFromBig(big.NewInt(1)))
	s.Push(testWordFromBig(big.NewInt(4)))
	if err := CallDataCopy(ctx); err != nil {
		t.Fatalf("CallDataCopy returned an error: %v", err)
	}

	if got, want := mem.Get(4, 3), []byte{0xBB, 0, 0}; !bytes.Equal(got, want) {
		t.Fatalf("CALLDATACOPY result = %x, want %x", got, want)
	}
}

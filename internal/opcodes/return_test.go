package opcodes

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestReturnCopiesMemoryRangeAndHalts(t *testing.T) {
	mem := memory.NewMemory()
	mem.Set(0, 3, []byte{0xAA, 0xBB, 0xCC})

	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(1)))

	ctx := &ExecutionContext{Stack: s, Memory: mem}
	if err := Execute(OpReturn, ctx); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}

	want := []byte{0xBB, 0xCC}
	if !bytes.Equal(ctx.ReturnData, want) {
		t.Fatalf("return data = %v, want %v", ctx.ReturnData, want)
	}
	if !ctx.Halted {
		t.Fatal("RETURN did not halt execution")
	}
	if ctx.Reverted {
		t.Fatal("RETURN marked the result as reverted")
	}
}

func TestRevertCopiesMemoryRangeAndMarksReverted(t *testing.T) {
	mem := memory.NewMemory()
	mem.Set(0, 2, []byte{0xAA, 0xBB})

	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(0)))

	ctx := &ExecutionContext{Stack: s, Memory: mem}
	if err := Execute(OpRevert, ctx); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}

	want := []byte{0xAA, 0xBB}
	if !bytes.Equal(ctx.ReturnData, want) {
		t.Fatalf("revert data = %v, want %v", ctx.ReturnData, want)
	}
	if !ctx.Halted {
		t.Fatal("REVERT did not halt execution")
	}
	if !ctx.Reverted {
		t.Fatal("REVERT did not mark the result as reverted")
	}
}

// ai wrote this so don't come after me can't be asked to do ts myself

package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestExecuteDispatchesAdd(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(3)))
	ctx := &ExecutionContext{Stack: s}
	if err := Execute(OpAdd, ctx); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}

	if got := s.Pop(); got.ToBig().Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("ADD result = %s, want 5", got.ToBig())
	}

}
func TestExecuteRejectsUnsupportedOpcode(t *testing.T) {
	s := stack.NewStack()
	ctx := &ExecutionContext{Stack: s}

	if err := Execute(0xFF, ctx); err == nil {
		t.Fatal("Execute did not return an error for an unsupported opcode")
	}
}

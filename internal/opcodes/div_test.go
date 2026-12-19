package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestDiv(t *testing.T) {
	s := stack.NewStack()
	s.Push(big.NewInt(2))
	s.Push(big.NewInt(10))

	Div(s)

	if got := s.Pop(); got.Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("DIV result = %s, want 5", got)
	}
}

func TestDivByZeroReturnsZero(t *testing.T) {
	s := stack.NewStack()
	s.Push(big.NewInt(0))
	s.Push(big.NewInt(10))

	Div(s)

	if got := s.Pop(); got.Sign() != 0 {
		t.Fatalf("DIV result = %s, want 0", got)
	}
}

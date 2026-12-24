package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestDiv(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(10)))

	Div(s)

	if got := mustPopForTest(t, s); got.ToBig().Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("DIV result = %v, want 5", got)
	}
}

func TestDivByZeroReturnsZero(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(0)))
	s.Push(testWordFromBig(big.NewInt(10)))

	Div(s)

	if got := mustPopForTest(t, s); got.Sign() != 0 {
		t.Fatalf("DIV result = %v, want 0", got)
	}
}

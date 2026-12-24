package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestMod(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(3)))
	s.Push(testWordFromBig(big.NewInt(10)))

	Mod(s)

	if got := mustPopForTest(t, s); got.ToBig().Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("MOD result = %v, want 1", got)
	}
}

func TestModByZeroReturnsZero(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(0)))
	s.Push(testWordFromBig(big.NewInt(10)))

	Mod(s)

	if got := mustPopForTest(t, s); got.Sign() != 0 {
		t.Fatalf("MOD result = %v, want 0", got)
	}
}

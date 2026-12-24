package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestMul(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(3)))
	s.Push(testWordFromBig(big.NewInt(4)))

	Mul(s)

	if got := mustPopForTest(t, s); got.ToBig().Cmp(big.NewInt(12)) != 0 {
		t.Fatalf("MUL result = %s, want 12", got.ToBig())
	}
}

func TestMulWrapsAt256Bits(t *testing.T) {
	s := stack.NewStack()
	twoTo255 := new(big.Int).Lsh(big.NewInt(1), 255)

	s.Push(testWordFromBig(twoTo255))
	s.Push(testWordFromBig(big.NewInt(2)))

	Mul(s)

	if got := mustPopForTest(t, s); got.Sign() != 0 {
		t.Fatalf("MUL result = %s, want 0", got.ToBig())
	}
}

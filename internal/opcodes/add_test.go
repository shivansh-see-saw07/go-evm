package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestAdd(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(3)))

	Add(s)

	if got := mustPopForTest(t, s); got.ToBig().Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("ADD result = %v , want 5", got)
	}
}
func TestAddWrapsAt256Bits(t *testing.T) {
	s := stack.NewStack()
	twoTo256 := new(big.Int).Lsh(big.NewInt(1), 256)
	maxUint256 := new(big.Int).Sub(twoTo256, big.NewInt(1))

	s.Push(testWordFromBig(maxUint256))
	s.Push(testWordFromBig(big.NewInt(1)))

	Add(s)

	if got := mustPopForTest(t, s); got.Sign() != 0 {
		t.Fatalf("ADD result = %v , want 0", got)
	}
}

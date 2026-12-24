package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestSub(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(5)))

	Sub(s)

	if got := mustPopForTest(t, s); got.ToBig().Cmp(big.NewInt(3)) != 0 {
		t.Fatalf("SUB result = %s, want 3", got.ToBig())
	}
}

func TestSubWrapsAt256Bits(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(1)))
	s.Push(testWordFromBig(big.NewInt(0)))

	Sub(s)

	twoTo256 := new(big.Int).Lsh(big.NewInt(1), 256)
	want := new(big.Int).Sub(twoTo256, big.NewInt(1))

	if got := mustPopForTest(t, s); got.ToBig().Cmp(want) != 0 {
		t.Fatalf("SUB result = %s, want %s", got.ToBig(), want)
	}
}

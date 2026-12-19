package opcodes

import (
	"math/big"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Mod(s *stack.Stack) {
	numerator := new(big.Int).Mod(s.Pop(), wordModulus)
	denominator := new(big.Int).Mod(s.Pop(), wordModulus)

	if denominator.Sign() == 0 {
		s.Push(big.NewInt(0))
		return
	}
	result := new(big.Int).Mod(numerator, denominator)
	s.Push(result)

}

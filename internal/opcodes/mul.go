package opcodes

import (
	"math/big"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Mul(s *stack.Stack) {
	a := s.Pop()
	b := s.Pop()

	result := new(big.Int).Mul(a, b)
	result.Mod(result, wordModulus)

	s.Push(result)
}

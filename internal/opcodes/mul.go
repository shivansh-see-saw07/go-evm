package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Mul(s *stack.Stack) {
	a := s.Pop()
	b := s.Pop()

	var result uint256.Int
	result.Mul(&a, &b)
	s.Push(result)
}

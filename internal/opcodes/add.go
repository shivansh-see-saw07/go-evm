package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Add(s *stack.Stack) {
	right := s.Pop()
	left := s.Pop()

	var result uint256.Int
	result.Add(&left, &right)
	s.Push(result)
}

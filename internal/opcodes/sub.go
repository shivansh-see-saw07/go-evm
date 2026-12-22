package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Sub(s *stack.Stack) {
	top := s.Pop()
	next := s.Pop()
	var result uint256.Int
	result.Sub(&top, &next)

	s.Push(result)
}

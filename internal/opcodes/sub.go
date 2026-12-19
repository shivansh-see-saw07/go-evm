package opcodes

import (
	"math/big"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Sub(s *stack.Stack) {
	top := s.Pop()
	next := s.Pop()
	result := new(big.Int).Sub(top, next)
	result.Mod(result, wordModulus)

	s.Push(result)
}

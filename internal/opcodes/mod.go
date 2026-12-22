package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Mod(s *stack.Stack) {
	numerator := s.Pop()
	denominator := s.Pop()

	var result uint256.Int
	result.Mod(&numerator, &denominator)
	s.Push(result)
}

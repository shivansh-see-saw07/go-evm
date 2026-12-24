package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func popStackValue(s *stack.Stack, operation string) (uint256.Int, error) {
	value, err := s.Pop()
	if err != nil {
		return uint256.Int{}, fmt.Errorf("%s: %w", operation, err)
	}
	return value, nil
}

func pushStackValue(s *stack.Stack, value uint256.Int, operation string) error {
	if err := s.Push(value); err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return nil
}

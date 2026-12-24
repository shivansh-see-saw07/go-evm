package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Add(s *stack.Stack) error {
	right, err := popStackValue(s, "ADD right operand")
	if err != nil {
		return err
	}
	left, err := popStackValue(s, "ADD left operand")
	if err != nil {
		return err
	}

	var result uint256.Int
	result.Add(&left, &right)
	return pushStackValue(s, result, "ADD result")
}

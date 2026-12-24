package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Sub(s *stack.Stack) error {
	top, err := popStackValue(s, "SUB top operand")
	if err != nil {
		return err
	}
	next, err := popStackValue(s, "SUB next operand")
	if err != nil {
		return err
	}
	var result uint256.Int
	result.Sub(&top, &next)
	return pushStackValue(s, result, "SUB result")
}

package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Mul(s *stack.Stack) error {
	a, err := popStackValue(s, "MUL first operand")
	if err != nil {
		return err
	}
	b, err := popStackValue(s, "MUL second operand")
	if err != nil {
		return err
	}

	var result uint256.Int
	result.Mul(&a, &b)
	return pushStackValue(s, result, "MUL result")
}

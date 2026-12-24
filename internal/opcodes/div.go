package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Div(s *stack.Stack) error {
	numerator, err := popStackValue(s, "DIV numerator")
	if err != nil {
		return err
	}
	denominator, err := popStackValue(s, "DIV denominator")
	if err != nil {
		return err
	}

	var result uint256.Int
	result.Div(&numerator, &denominator)
	return pushStackValue(s, result, "DIV result")
}

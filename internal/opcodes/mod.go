package opcodes

import (
	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func Mod(s *stack.Stack) error {
	numerator, err := popStackValue(s, "MOD numerator")
	if err != nil {
		return err
	}
	denominator, err := popStackValue(s, "MOD denominator")
	if err != nil {
		return err
	}

	var result uint256.Int
	result.Mod(&numerator, &denominator)
	return pushStackValue(s, result, "MOD result")
}

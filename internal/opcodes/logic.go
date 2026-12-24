package opcodes

import "github.com/holiman/uint256"

func Lt(ctx *ExecutionContext) error {
	top, err := popStackValue(ctx.Stack, "LT top operand")
	if err != nil {
		return err
	}
	next, err := popStackValue(ctx.Stack, "LT next operand")
	if err != nil {
		return err
	}
	var result uint256.Int
	if top.Lt(&next) {
		result.SetUint64(1)
	}
	return pushStackValue(ctx.Stack, result, "LT result")
}

func Eq(ctx *ExecutionContext) error {
	top, err := popStackValue(ctx.Stack, "EQ top operand")
	if err != nil {
		return err
	}
	next, err := popStackValue(ctx.Stack, "EQ next operand")
	if err != nil {
		return err
	}
	var result uint256.Int
	if top.Eq(&next) {
		result.SetUint64(1)
	}
	return pushStackValue(ctx.Stack, result, "EQ result")
}

func IsZero(ctx *ExecutionContext) error {
	value, err := popStackValue(ctx.Stack, "ISZERO operand")
	if err != nil {
		return err
	}
	var result uint256.Int
	if value.IsZero() {
		result.SetUint64(1)
	}
	return pushStackValue(ctx.Stack, result, "ISZERO result")
}

func And(ctx *ExecutionContext) error {
	top, err := popStackValue(ctx.Stack, "AND top operand")
	if err != nil {
		return err
	}
	next, err := popStackValue(ctx.Stack, "AND next operand")
	if err != nil {
		return err
	}
	var result uint256.Int
	result.And(&top, &next)
	return pushStackValue(ctx.Stack, result, "AND result")
}

func Shl(ctx *ExecutionContext) error {
	shift, err := popStackValue(ctx.Stack, "SHL shift")
	if err != nil {
		return err
	}
	value, err := popStackValue(ctx.Stack, "SHL value")
	if err != nil {
		return err
	}
	var result uint256.Int
	if shift.BitLen() < 9 {
		result.Lsh(&value, uint(shift.Uint64()))
	}
	return pushStackValue(ctx.Stack, result, "SHL result")
}

func Shr(ctx *ExecutionContext) error {
	shift, err := popStackValue(ctx.Stack, "SHR shift")
	if err != nil {
		return err
	}
	value, err := popStackValue(ctx.Stack, "SHR value")
	if err != nil {
		return err
	}
	var result uint256.Int
	if shift.BitLen() < 9 {
		result.Rsh(&value, uint(shift.Uint64()))
	}
	return pushStackValue(ctx.Stack, result, "SHR result")
}

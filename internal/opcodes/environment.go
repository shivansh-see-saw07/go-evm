package opcodes

import "github.com/holiman/uint256"

func Address(ctx *ExecutionContext) error {
	var value uint256.Int
	value.SetBytes(ctx.Address[:])
	return pushStackValue(ctx.Stack, value, "ADDRESS")
}

func Caller(ctx *ExecutionContext) error {
	var value uint256.Int
	value.SetBytes(ctx.Caller[:])
	return pushStackValue(ctx.Stack, value, "CALLER")
}

func CallValue(ctx *ExecutionContext) error {
	var value uint256.Int
	value.SetBytes(ctx.CallValue[:])
	return pushStackValue(ctx.Stack, value, "CALLVALUE")
}

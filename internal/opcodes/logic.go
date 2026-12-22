package opcodes

import "github.com/holiman/uint256"

func Lt(ctx *ExecutionContext) error {
	top := ctx.Stack.Pop()
	next := ctx.Stack.Pop()
	var result uint256.Int
	if top.Lt(&next) {
		result.SetUint64(1)
	}
	ctx.Stack.Push(result)
	return nil
}

func Eq(ctx *ExecutionContext) error {
	top := ctx.Stack.Pop()
	next := ctx.Stack.Pop()
	var result uint256.Int
	if top.Eq(&next) {
		result.SetUint64(1)
	}
	ctx.Stack.Push(result)
	return nil
}

func IsZero(ctx *ExecutionContext) error {
	value := ctx.Stack.Pop()
	var result uint256.Int
	if value.IsZero() {
		result.SetUint64(1)
	}
	ctx.Stack.Push(result)
	return nil
}

func And(ctx *ExecutionContext) error {
	top := ctx.Stack.Pop()
	next := ctx.Stack.Pop()
	var result uint256.Int
	result.And(&top, &next)
	ctx.Stack.Push(result)
	return nil
}

func Shl(ctx *ExecutionContext) error {
	shift := ctx.Stack.Pop()
	value := ctx.Stack.Pop()
	var result uint256.Int
	if shift.BitLen() < 9 {
		result.Lsh(&value, uint(shift.Uint64()))
	}
	ctx.Stack.Push(result)
	return nil
}

func Shr(ctx *ExecutionContext) error {
	shift := ctx.Stack.Pop()
	value := ctx.Stack.Pop()
	var result uint256.Int
	if shift.BitLen() < 9 {
		result.Rsh(&value, uint(shift.Uint64()))
	}
	ctx.Stack.Push(result)
	return nil
}

package opcodes

func Pop(ctx *ExecutionContext) error {
	ctx.Stack.Pop()
	return nil
}

func Dup1(ctx *ExecutionContext) error {
	ctx.Stack.Push(ctx.Stack.Peek())
	return nil
}

func Swap1(ctx *ExecutionContext) error {
	ctx.Stack.SwapTop()
	return nil
}

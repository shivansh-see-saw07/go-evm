package opcodes

func Pop(ctx *ExecutionContext) error {
	_, err := popStackValue(ctx.Stack, "POP")
	return err
}

func Dup1(ctx *ExecutionContext) error {
	value, err := ctx.Stack.Peek()
	if err != nil {
		return err
	}
	return pushStackValue(ctx.Stack, value, "DUP1")
}

func Swap1(ctx *ExecutionContext) error {
	return ctx.Stack.SwapTop()
}

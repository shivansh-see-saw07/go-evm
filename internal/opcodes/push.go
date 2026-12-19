package opcodes

import (
	"fmt"
	"math/big"
)

func Push1(ctx *ExecutionContext) error {
	if ctx.PC >= uint64(len(ctx.Code)) {
		return fmt.Errorf("PUSH1 is missing it's immediate byte at the Program Counter %d", ctx.PC)
	}
	value := new(big.Int).SetUint64(uint64(ctx.Code[ctx.PC]))
	ctx.PC++
	ctx.Stack.Push(value)
	return nil
}

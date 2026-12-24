package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
)

func Push1(ctx *ExecutionContext) error {
	if ctx.PC >= uint64(len(ctx.Code)) {
		return fmt.Errorf("PUSH1 is missing it's immediate byte at the Program Counter %d", ctx.PC)
	}
	var value uint256.Int
	value.SetUint64(uint64(ctx.Code[ctx.PC]))
	ctx.PC++
	return pushStackValue(ctx.Stack, value, "PUSH1")
}

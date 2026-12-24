package opcodes

import (
	"fmt"
)

func Return(ctx *ExecutionContext) error {
	return stopWithMemoryOutput(ctx, false)
}
func Revert(ctx *ExecutionContext) error {
	return stopWithMemoryOutput(ctx, true)
}
func stopWithMemoryOutput(ctx *ExecutionContext, reverted bool) error {
	offset, err := popStackValue(ctx.Stack, "RETURN offset")
	if err != nil {
		return err
	}
	size, err := popStackValue(ctx.Stack, "RETURN size")
	if err != nil {
		return err
	}

	if !offset.IsUint64() {
		return fmt.Errorf("return offset does not fit uint64")
	}
	if !size.IsUint64() {
		return fmt.Errorf("return size does not fir uint64")
	}
	if err := expandMemory(ctx, memoryRange{offset: offset.Uint64(), size: size.Uint64()}); err != nil {
		return fmt.Errorf("return memory: %w", err)
	}
	ctx.ReturnData = ctx.Memory.Get(offset.Uint64(), size.Uint64())
	ctx.Reverted = reverted
	ctx.Halted = true
	return nil
}

// return and revert call the same helpter becasue they behave the same way i.e halt
//
// // the top stack value is the offset , the next value is the size , isUinit64 checks whether they can be used by memory.get
// // heheheheh its fun but tiring

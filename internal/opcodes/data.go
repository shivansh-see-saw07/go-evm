package opcodes

import "github.com/holiman/uint256"

func MLoad(ctx *ExecutionContext) error {
	offset, err := stackUint64(ctx.Stack.Pop(), "MLOAD offset")
	if err != nil {
		return err
	}
	if err := validateMemoryRange(offset, 32); err != nil {
		return err
	}

	value := ctx.Memory.Get(offset, 32)
	var word uint256.Int
	word.SetBytes(value)
	ctx.Stack.Push(word)
	return nil
}

func MStore(ctx *ExecutionContext) error {
	offset, err := stackUint64(ctx.Stack.Pop(), "MSTORE offset")
	if err != nil {
		return err
	}
	value := wordFromUint256(ctx.Stack.Pop())
	if err := validateMemoryRange(offset, uint64(len(value))); err != nil {
		return err
	}

	ctx.Memory.Set(offset, uint64(len(value)), value[:])
	return nil
}

func CallDataLoad(ctx *ExecutionContext) error { // call ke haath pair as it also needs to pass input and inspet the frame's context
	offset := ctx.Stack.Pop()
	word := make([]byte, 32)
	if start, overflow := offset.Uint64WithOverflow(); !overflow {
		if start < uint64(len(ctx.InputData)) {
			copy(word, ctx.InputData[start:])
		}
	}
	var value uint256.Int
	value.SetBytes(word)
	ctx.Stack.Push(value)
	return nil
}

func CallDataSize(ctx *ExecutionContext) error {
	var size uint256.Int
	size.SetUint64(uint64(len(ctx.InputData)))
	ctx.Stack.Push(size)
	return nil
}

func CallDataCopy(ctx *ExecutionContext) error {
	destinationOffsetArg := ctx.Stack.Pop()
	sourceOffset := ctx.Stack.Pop()
	size, err := stackUint64(ctx.Stack.Pop(), "CALLDATACOPY size")
	if err != nil {
		return err
	}
	if size == 0 {
		return nil
	}

	destinationOffset, err := stackUint64(destinationOffsetArg, "CALLDATACOPY destination offset")
	if err != nil {
		return err
	}
	if err := validateMemoryRange(destinationOffset, size); err != nil {
		return err
	}

	copied := make([]byte, size)
	if start, overflow := sourceOffset.Uint64WithOverflow(); !overflow {
		if start < uint64(len(ctx.InputData)) {
			copy(copied, ctx.InputData[start:])
		}
	}
	ctx.Memory.Set(destinationOffset, size, copied)
	return nil
}

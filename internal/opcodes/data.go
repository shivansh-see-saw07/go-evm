package opcodes

import "github.com/holiman/uint256"

func MLoad(ctx *ExecutionContext) error {
	offsetArg, err := popStackValue(ctx.Stack, "MLOAD offset")
	if err != nil {
		return err
	}
	offset, err := stackUint64(offsetArg, "MLOAD offset")
	if err != nil {
		return err
	}
	if err := expandMemory(ctx, memoryRange{offset: offset, size: 32}); err != nil {
		return err
	}

	value := ctx.Memory.Get(offset, 32)
	var word uint256.Int
	word.SetBytes(value)
	return pushStackValue(ctx.Stack, word, "MLOAD result")
}

func MStore(ctx *ExecutionContext) error {
	offsetArg, err := popStackValue(ctx.Stack, "MSTORE offset")
	if err != nil {
		return err
	}
	valueArg, err := popStackValue(ctx.Stack, "MSTORE value")
	if err != nil {
		return err
	}
	offset, err := stackUint64(offsetArg, "MSTORE offset")
	if err != nil {
		return err
	}
	value := wordFromUint256(valueArg)
	if err := expandMemory(ctx, memoryRange{offset: offset, size: uint64(len(value))}); err != nil {
		return err
	}

	ctx.Memory.Set(offset, uint64(len(value)), value[:])
	return nil
}

func CallDataLoad(ctx *ExecutionContext) error {
	offset, err := popStackValue(ctx.Stack, "CALLDATALOAD offset")
	if err != nil {
		return err
	}
	word := make([]byte, 32)
	if start, overflow := offset.Uint64WithOverflow(); !overflow {
		if start < uint64(len(ctx.InputData)) {
			copy(word, ctx.InputData[start:])
		}
	}
	var value uint256.Int
	value.SetBytes(word)
	return pushStackValue(ctx.Stack, value, "CALLDATALOAD result")
}

func CallDataSize(ctx *ExecutionContext) error {
	var size uint256.Int
	size.SetUint64(uint64(len(ctx.InputData)))
	return pushStackValue(ctx.Stack, size, "CALLDATASIZE result")
}

func CallDataCopy(ctx *ExecutionContext) error {
	destinationOffsetArg, err := popStackValue(ctx.Stack, "CALLDATACOPY destination offset")
	if err != nil {
		return err
	}
	sourceOffset, err := popStackValue(ctx.Stack, "CALLDATACOPY source offset")
	if err != nil {
		return err
	}
	sizeArg, err := popStackValue(ctx.Stack, "CALLDATACOPY size")
	if err != nil {
		return err
	}
	size, err := stackUint64(sizeArg, "CALLDATACOPY size")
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
	if err := expandMemory(ctx, memoryRange{offset: destinationOffset, size: size}); err != nil {
		return err
	}
	copyCost, err := copyWordGas(size)
	if err != nil {
		return err
	}
	if ctx.Gas != nil {
		if err := ctx.Gas.Consume(copyCost); err != nil {
			return err
		}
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

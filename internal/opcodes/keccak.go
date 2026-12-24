package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
	"golang.org/x/crypto/sha3"
)

func Keccak256(ctx *ExecutionContext) error {
	offsetArg, err := popStackValue(ctx.Stack, "KECCAK256 offset")
	if err != nil {
		return err
	}
	sizeArg, err := popStackValue(ctx.Stack, "KECCAK256 size")
	if err != nil {
		return err
	}
	size, err := stackUint64(sizeArg, "KECCAK256 size")
	if err != nil {
		return err
	}
	var offset uint64
	if size != 0 {
		offset, err = stackUint64(offsetArg, "KECCAK256 offset")
		if err != nil {
			return err
		}
		if err := validateMemoryRange(offset, size); err != nil {
			return fmt.Errorf("KECCAK256: %w", err)
		}
	}
	if err := expandMemory(ctx, memoryRange{offset: offset, size: size}); err != nil {
		return fmt.Errorf("KECCAK256: %w", err)
	}

	words := size / 32
	if size%32 != 0 {
		words++
	}
	if ctx.Gas != nil {
		if err := ctx.Gas.Consume(words * 6); err != nil {
			return err
		}
	}

	data, zeroPadding := ctx.Memory.View(offset, size)
	hash := sha3.NewLegacyKeccak256()
	_, _ = hash.Write(data)
	var zeroes [32]byte
	for zeroPadding > 0 {
		chunkSize := min(zeroPadding, uint64(len(zeroes)))
		_, _ = hash.Write(zeroes[:int(chunkSize)])
		zeroPadding -= chunkSize
	}
	var digestBytes [32]byte
	hash.Sum(digestBytes[:0])
	var digest uint256.Int
	digest.SetBytes(digestBytes[:])
	return pushStackValue(ctx.Stack, digest, "KECCAK256 result")
}

package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
	"golang.org/x/crypto/sha3"
)

func Keccak256(ctx *ExecutionContext) error {
	offsetArg := ctx.Stack.Pop()
	size, err := stackUint64(ctx.Stack.Pop(), "KECCAK256 size")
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

	words := size / 32
	if size%32 != 0 {
		words++
	}
	if ctx.Gas != nil {
		if err := ctx.Gas.Consume(words * 6); err != nil {
			return err
		}
	}

	data := ctx.Memory.Get(offset, size)
	hash := sha3.NewLegacyKeccak256()
	_, _ = hash.Write(data)
	var digest uint256.Int
	digest.SetBytes(hash.Sum(nil))
	ctx.Stack.Push(digest)
	return nil
}

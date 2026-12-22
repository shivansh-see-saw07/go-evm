package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func SLoad(ctx *ExecutionContext) error { // pop a value read its value convert it into a uint256 word and push
	key := wordFromUint256(ctx.Stack.Pop())
	value, err := ctx.State.GetStorage(ctx.Address, key)

	if err != nil {
		return fmt.Errorf("SLOAD: %w", err)
	}
	var word uint256.Int
	word.SetBytes(value[:])
	ctx.Stack.Push(word)
	return nil
}
func SStore(ctx *ExecutionContext) error { // pop the effin key first then the value
	key := wordFromUint256(ctx.Stack.Pop())
	value := wordFromUint256(ctx.Stack.Pop())

	if err := ctx.State.SetStorage(ctx.Address, key, value); err != nil {
		return fmt.Errorf("SSTORE: %w", err)

	}
	return nil
}
func wordFromUint256(value uint256.Int) storage.Word {
	return storage.Word(value.Bytes32())
}

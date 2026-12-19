package opcodes

import (
	"fmt"
	"math/big"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func SLoad(ctx *ExecutionContext) error { // pop a value read its value convert it into bigInt and push
	key := wordFromBigInt(ctx.Stack.Pop())
	value, err := ctx.State.GetStorage(ctx.Address, key)

	if err != nil {
		return fmt.Errorf("SLOAD: %w", err)
	}
	ctx.Stack.Push(new(big.Int).SetBytes(value[:]))
	return nil
}
func SStore(ctx *ExecutionContext) error { // pop the effin key first then the value
	key := wordFromBigInt(ctx.Stack.Pop())
	value := wordFromBigInt(ctx.Stack.Pop())

	if err := ctx.State.SetStorage(ctx.Address, key, value); err != nil {
		return fmt.Errorf("SSTORE: %w", err)

	}
	return nil
}
func wordFromBigInt(value *big.Int) storage.Word { // encodes the integer as a 32 byte word , modulo laga kar making it evm compatible
	unsigned := new(big.Int).Mod(value, wordModulus)
	encoded := unsigned.Bytes()
	var word storage.Word
	copy(word[len(word)-len(encoded):], encoded)
	return word
}

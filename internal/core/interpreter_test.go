package core

import (
	"errors"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/gas"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestRunExecutesArithmeticBytecode(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 2,
		opcodes.OpPush1, 3,
		opcodes.OpAdd,
	}

	result, err := Run(code)
	if err != nil {
		t.Fatalf("Run returned an error: %v", err)
	}

	if got := mustPopStackForTest(t, result.Stack); got.ToBig().Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("top of stack = %s, want 5", got.ToBig())
	}
}

func TestRunReturnsErrorForUnsupportedOpcode(t *testing.T) {
	_, err := Run([]byte{0xFF})
	if err == nil {
		t.Fatal("Run did not return an error for an unsupported opcode")
	}
}

func TestRunJumpsToJumpDest(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 4,
		opcodes.OpJump,
		0xFE,
		opcodes.OpJumpDest,
		opcodes.OpPush1, 42,
	}

	result, err := Run(code)
	if err != nil {
		t.Fatalf("Run returned an error: %v", err)
	}

	if got := mustPopStackForTest(t, result.Stack); got.ToBig().Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("top of stack = %s, want 42", got.ToBig())
	}
}

func TestRunRejectsInvalidJumpDestination(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 2,
		opcodes.OpJump,
	}

	_, err := Run(code)
	if err == nil {
		t.Fatal("Run did not return an error for an invalid jump destination")
	}

}
func TestRunStopsAfterReturn(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 2,
		opcodes.OpPush1, 0,
		opcodes.OpReturn,
		0xFF,
	}

	result, err := Run(code)
	if err != nil {
		t.Fatalf("Run returned an error: %v", err)
	}
	if len(result.ReturnData) != 2 {
		t.Fatalf("return data length = %d, want 2", len(result.ReturnData))
	}
	if result.Reverted {
		t.Fatal("RETURN marked the result as reverted")
	}
}

func TestRunWithGasTracksUsage(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 2,
		opcodes.OpPush1, 3,
		opcodes.OpAdd,
	}

	result, err := RunWithGas(code, 20)
	if err != nil {
		t.Fatalf("RunWithGas returned an error: %v", err)
	}

	if result.GasUsed != 9 {
		t.Fatalf("GasUsed = %d, want 9", result.GasUsed)
	}
	if result.GasRemaining != 11 {
		t.Fatalf("GasRemaining = %d, want 11", result.GasRemaining)
	}
}

func TestRunWithGasReturnsOutOfGas(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 2,
		opcodes.OpPush1, 3,
		opcodes.OpAdd,
	}

	result, err := RunWithGas(code, 8)
	if !errors.Is(err, gas.ErrOutOfGas) {
		t.Fatalf("error = %v, want ErrOutOfGas", err)
	}
	if result == nil {
		t.Fatal("RunWithGas returned a nil result on out of gas")
	}

	if result.GasUsed != 8 {
		t.Fatalf("GasUsed = %d, want 8", result.GasUsed)
	}
	if result.GasRemaining != 0 {
		t.Fatalf("GasRemaining = %d, want 0", result.GasRemaining)
	}
}

func TestMemoryOpcodesChargeExpansionGas(t *testing.T) {
	tests := []struct {
		name string
		code []byte
		gas  uint64
	}{
		{
			name: "MSTORE first word expands memory",
			code: []byte{opcodes.OpPush1, 0xAA, opcodes.OpPush1, 0, opcodes.OpMstore},
			gas:  12, // two PUSH1s, MSTORE, and one memory word
		},
		{
			name: "MSTORE within allocated word has no extra expansion",
			code: []byte{
				opcodes.OpPush1, 0xAA, opcodes.OpPush1, 0, opcodes.OpMstore,
				opcodes.OpPush1, 0xBB, opcodes.OpPush1, 0, opcodes.OpMstore,
			},
			gas: 21,
		},
		{
			name: "KECCAK expands fresh memory",
			code: []byte{opcodes.OpPush1, 32, opcodes.OpPush1, 0, opcodes.OpKeccak256},
			gas:  45, // two PUSH1s, KECCAK base, one word, and one memory word
		},
		{
			name: "CALLDATACOPY charges copy and expansion",
			code: []byte{opcodes.OpPush1, 1, opcodes.OpPush1, 0, opcodes.OpPush1, 0, opcodes.OpCallDataCopy},
			gas:  18, // three PUSH1s, CALLDATACOPY, copy word, and one memory word
		},
		{
			name: "RETURN expands memory",
			code: []byte{opcodes.OpPush1, 32, opcodes.OpPush1, 0, opcodes.OpReturn},
			gas:  9, // two PUSH1s and one memory word
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := RunWithGas(test.code, 100)
			if err != nil {
				t.Fatal(err)
			}
			if result.GasUsed != test.gas {
				t.Fatalf("GasUsed = %d, want %d", result.GasUsed, test.gas)
			}
		})
	}
}

func TestMemoryExpansionOutOfGasConsumesGasBeforeGrowing(t *testing.T) {
	code := []byte{opcodes.OpPush1, 0xAA, opcodes.OpPush1, 0, opcodes.OpMstore}
	result, err := RunWithGas(code, 11)
	if !errors.Is(err, gas.ErrOutOfGas) {
		t.Fatalf("error = %v, want ErrOutOfGas", err)
	}
	if result.GasUsed != 11 || result.GasRemaining != 0 {
		t.Fatalf("gas used/remaining = %d/%d, want 11/0", result.GasUsed, result.GasRemaining)
	}
}

func TestRunStackUnderflowReturnsErrorAndConsumesGas(t *testing.T) {
	result, err := RunWithGas([]byte{opcodes.OpPop}, 20)
	if !errors.Is(err, stack.ErrUnderflow) {
		t.Fatalf("RunWithGas error = %v, want stack underflow", err)
	}
	if result == nil || !result.Failed {
		t.Fatalf("result = %+v, want failed execution result", result)
	}
	if result.GasUsed != 20 || result.GasRemaining != 0 {
		t.Fatalf("gas used/remaining = %d/%d, want 20/0", result.GasUsed, result.GasRemaining)
	}
}

func TestRunStackOverflowReturnsErrorAndConsumesGas(t *testing.T) {
	const gasLimit = uint64(4_000)
	code := make([]byte, 2*(stack.MaxDepth+1))
	for index := 0; index < len(code); index += 2 {
		code[index] = opcodes.OpPush1
	}

	result, err := RunWithGas(code, gasLimit)
	if !errors.Is(err, stack.ErrOverflow) {
		t.Fatalf("RunWithGas error = %v, want stack overflow", err)
	}
	if result == nil || !result.Failed {
		t.Fatalf("result = %+v, want failed execution result", result)
	}
	if result.GasUsed != gasLimit || result.GasRemaining != 0 {
		t.Fatalf("gas used/remaining = %d/%d, want %d/0", result.GasUsed, result.GasRemaining, gasLimit)
	}
}

func TestRunSStoreThenSLoad(t *testing.T) {
	state := storage.NewMemoryState()
	address := storage.Address{0xAA}
	code := []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
		opcodes.OpPush1, 1,
		opcodes.OpSload,
	}

	result, err := RunWithState(code, 30_000, state, address)
	if err != nil {
		t.Fatalf("RunWithState returned an error: %v", err)
	}

	if got := mustPopStackForTest(t, result.Stack); got.ToBig().Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("SLOAD result = %s, want 42", got.ToBig())
	}

	stored, err := state.GetStorage(address, storage.Word{31: 1})
	if err != nil {
		t.Fatalf("GetStorage returned an error: %v", err)
	}
	if want := (storage.Word{31: 42}); stored != want {
		t.Fatalf("stored word = %v, want %v", stored, want)
	}
}

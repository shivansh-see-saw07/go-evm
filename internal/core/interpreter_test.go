package core

import (
	"errors"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/gas"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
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

	if got := result.Stack.Pop(); got.Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("top of stack = %s, want 5", got)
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

	if got := result.Stack.Pop(); got.Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("top of stack = %s, want 42", got)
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

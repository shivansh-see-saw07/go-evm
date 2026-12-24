package core

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
)

func TestRunExecutesComparisonAndBitwiseOpcodes(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 2,
		opcodes.OpPush1, 1,
		opcodes.OpLt,
		opcodes.OpPush1, 7,
		opcodes.OpPush1, 7,
		opcodes.OpEq,
		opcodes.OpPush1, 0,
		opcodes.OpIsZero,
		opcodes.OpPush1, 0xF0,
		opcodes.OpPush1, 0x3C,
		opcodes.OpAnd,
		opcodes.OpPush1, 1,
		opcodes.OpPush1, 8,
		opcodes.OpShl,
		opcodes.OpDup1,
		opcodes.OpPush1, 8,
		opcodes.OpShr,
	}

	result, err := Run(code)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	wantTopFirst := []uint64{1, 256, 0x30, 1, 1, 1}
	for index, want := range wantTopFirst {
		gotWord := mustPopStackForTest(t, result.Stack)
		if got := gotWord.Uint64(); got != want {
			t.Errorf("result %d from top = %d, want %d", index, got, want)
		}
	}
}

func TestRunShiftBy256OrMoreProducesZero(t *testing.T) {
	code := []byte{
		opcodes.OpPush1, 1,
		opcodes.OpPush1, 255,
		opcodes.OpPush1, 1,
		opcodes.OpAdd,
		opcodes.OpShl,
	}

	result, err := Run(code)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := mustPopStackForTest(t, result.Stack); !got.IsZero() {
		t.Fatalf("SHL by 256 = %s, want 0", got.ToBig())
	}
}

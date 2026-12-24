package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestPush1ReadsImmediateAndAdvancesPC(t *testing.T) {
	ctx := &ExecutionContext{
		Code:  []byte{0x2A},
		Stack: stack.NewStack(),
	}

	if err := Execute(OpPush1, ctx); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}

	if ctx.PC != 1 {
		t.Fatalf("PC = %d, want 1", ctx.PC)
	}

	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(big.NewInt(42)) != 0 {
		t.Fatalf("PUSH1 value = %s, want 42", got.ToBig())
	}
}

func TestPush1ErrorsWhenImmediateIsMissing(t *testing.T) {
	ctx := &ExecutionContext{
		Stack: stack.NewStack(),
	}

	if err := Execute(OpPush1, ctx); err == nil {
		t.Fatal("Execute did not return an error for missing PUSH1 data")
	}

	if ctx.PC != 0 {
		t.Fatalf("PC = %d after missing data, want 0", ctx.PC)
	}
}

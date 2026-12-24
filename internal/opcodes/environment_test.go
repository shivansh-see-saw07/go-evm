package opcodes

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestEnvironmentOpcodesPushFrameValues(t *testing.T) {
	ctx := &ExecutionContext{
		Stack:     stack.NewStack(),
		Address:   storage.Address{19: 1},
		Caller:    storage.Address{19: 2},
		CallValue: storage.Word{31: 3},
	}

	for _, opcode := range []byte{OpAddress, OpCaller, OpCallValue} {
		if err := Execute(opcode, ctx); err != nil {
			t.Fatalf("Execute(%#x) returned an error: %v", opcode, err)
		}
	}

	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(big.NewInt(3)) != 0 {
		t.Fatalf("CALLVALUE = %v, want 3", got)
	}
	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(big.NewInt(2)) != 0 {
		t.Fatalf("CALLER = %v, want 2", got)
	}
	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("ADDRESS = %v, want 1", got)
	}
}

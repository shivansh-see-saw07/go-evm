package opcodes

import (
	"errors"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestExecuteDispatchesAdd(t *testing.T) {
	s := stack.NewStack()
	s.Push(testWordFromBig(big.NewInt(2)))
	s.Push(testWordFromBig(big.NewInt(3)))
	ctx := &ExecutionContext{Stack: s}
	if err := Execute(OpAdd, ctx); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}

	if got := mustPopForTest(t, s); got.ToBig().Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("ADD result = %s, want 5", got.ToBig())
	}

}
func TestExecuteRejectsUnsupportedOpcode(t *testing.T) {
	s := stack.NewStack()
	ctx := &ExecutionContext{Stack: s}

	if err := Execute(0xFF, ctx); err == nil {
		t.Fatal("Execute did not return an error for an unsupported opcode")
	}
}

func TestJumpTableStackBounds(t *testing.T) {
	tests := []struct {
		name   string
		opcode byte
		pops   int
		pushes int
	}{
		{"ADD", OpAdd, 2, 1}, {"MUL", OpMul, 2, 1}, {"SUB", OpSub, 2, 1},
		{"DIV", OpDiv, 2, 1}, {"MOD", OpMod, 2, 1}, {"LT", OpLt, 2, 1},
		{"EQ", OpEq, 2, 1}, {"ISZERO", OpIsZero, 1, 1}, {"AND", OpAnd, 2, 1},
		{"SHL", OpShl, 2, 1}, {"SHR", OpShr, 2, 1}, {"PUSH1", OpPush1, 0, 1},
		{"POP", OpPop, 1, 0}, {"JUMP", OpJump, 1, 0}, {"JUMPI", OpJumpi, 2, 0},
		{"JUMPDEST", OpJumpDest, 0, 0}, {"DUP1", OpDup1, 1, 2}, {"SWAP1", OpSwap1, 2, 2},
		{"KECCAK256", OpKeccak256, 2, 1}, {"RETURN", OpReturn, 2, 0}, {"REVERT", OpRevert, 2, 0},
		{"SLOAD", OpSload, 1, 1}, {"SSTORE", OpSstore, 2, 0}, {"ADDRESS", OpAddress, 0, 1},
		{"CALLER", OpCaller, 0, 1}, {"CALLVALUE", OpCallValue, 0, 1}, {"MLOAD", OpMload, 1, 1},
		{"MSTORE", OpMstore, 2, 0}, {"CALLDATALOAD", OpCallDataLoad, 1, 1},
		{"CALLDATASIZE", OpCallDataSize, 0, 1}, {"CALLDATACOPY", OpCallDataCopy, 3, 0},
		{"CALL", OpCall, 7, 1}, {"CREATE", OpCreate, 3, 1},
	}

	seen := make(map[byte]bool, len(tests))
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			seen[test.opcode] = true
			spec := jumpTable[test.opcode]
			if spec.handler == nil {
				t.Fatal("opcode is missing from jump table")
			}
			wantMax := stack.MaxDepth - test.pushes + test.pops
			if wantMax > stack.MaxDepth {
				wantMax = stack.MaxDepth
			}
			if spec.minStack != test.pops || spec.maxStack != wantMax {
				t.Fatalf("stack bounds = [%d,%d], want [%d,%d]", spec.minStack, spec.maxStack, test.pops, wantMax)
			}
			if err := validateStackDepth(test.opcode, test.pops); err != nil {
				t.Fatalf("minimum valid depth rejected: %v", err)
			}
			if test.pops > 0 {
				if err := validateStackDepth(test.opcode, test.pops-1); !errors.Is(err, stack.ErrUnderflow) {
					t.Fatalf("depth below minimum error = %v, want ErrUnderflow", err)
				}
				if err := Execute(test.opcode, &ExecutionContext{Stack: stack.NewStack()}); !errors.Is(err, stack.ErrUnderflow) {
					t.Fatalf("Execute on empty stack error = %v, want ErrUnderflow", err)
				}
			}
			if err := validateStackDepth(test.opcode, wantMax); err != nil {
				t.Fatalf("maximum valid depth rejected: %v", err)
			}
			if err := validateStackDepth(test.opcode, wantMax+1); !errors.Is(err, stack.ErrOverflow) {
				t.Fatalf("depth above maximum error = %v, want ErrOverflow", err)
			}
		})
	}

	for opcode, spec := range jumpTable {
		if spec.handler != nil && !seen[byte(opcode)] {
			t.Errorf("jump-table opcode 0x%02x has no boundary test", opcode)
		}
	}
}

func TestExecuteRejectsStackGrowthPastMaximum(t *testing.T) {
	for _, opcode := range []byte{OpPush1, OpDup1} {
		s := stack.NewStack()
		for i := 0; i < stack.MaxDepth; i++ {
			if err := s.Push(testWordFromBig(big.NewInt(int64(i)))); err != nil {
				t.Fatal(err)
			}
		}
		if err := Execute(opcode, &ExecutionContext{Stack: s, Code: []byte{0}}); !errors.Is(err, stack.ErrOverflow) {
			t.Errorf("Execute opcode 0x%02x at full stack error = %v, want ErrOverflow", opcode, err)
		}
	}
}

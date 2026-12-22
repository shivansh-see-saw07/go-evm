package gas

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
)

func TestOpcodeCost(t *testing.T) {
	tests := []struct {
		name   string
		opcode byte
		want   uint64
	}{
		{name: "ADD", opcode: opcodes.OpAdd, want: 3},
		{name: "MUL", opcode: opcodes.OpMul, want: 5},
		{name: "SUB", opcode: opcodes.OpSub, want: 3},
		{name: "DIV", opcode: opcodes.OpDiv, want: 5},
		{name: "MOD", opcode: opcodes.OpMod, want: 5},
		{name: "LT", opcode: opcodes.OpLt, want: 3},
		{name: "EQ", opcode: opcodes.OpEq, want: 3},
		{name: "ISZERO", opcode: opcodes.OpIsZero, want: 3},
		{name: "AND", opcode: opcodes.OpAnd, want: 3},
		{name: "SHL", opcode: opcodes.OpShl, want: 3},
		{name: "SHR", opcode: opcodes.OpShr, want: 3},
		{name: "PUSH1", opcode: opcodes.OpPush1, want: 3},
		{name: "JUMP", opcode: opcodes.OpJump, want: 8},
		{name: "JUMPI", opcode: opcodes.OpJumpi, want: 10},
		{name: "KECCAK256 base", opcode: opcodes.OpKeccak256, want: 30},
		{name: "POP", opcode: opcodes.OpPop, want: 2},
		{name: "DUP1", opcode: opcodes.OpDup1, want: 3},
		{name: "SWAP1", opcode: opcodes.OpSwap1, want: 3},
		{name: "JUMPDEST", opcode: opcodes.OpJumpDest, want: 1},
		{name: "RETURN", opcode: opcodes.OpReturn, want: 0},
		{name: "REVERT", opcode: opcodes.OpRevert, want: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := OpcodeCost(test.opcode)
			if !ok {
				t.Fatalf("OpcodeCost(%s) did not find a cost", test.name)
			}
			if got != test.want {
				t.Fatalf("OpcodeCost(%s) = %d, want %d", test.name, got, test.want)
			}
		})
	}
}

func TestOpcodeCostUnknownOpcode(t *testing.T) {
	if _, ok := OpcodeCost(0xFF); ok {
		t.Fatal("OpcodeCost(0xFF) found a cost for an unknown opcode")
	}
}

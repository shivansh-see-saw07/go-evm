package opcodes

import (
	"fmt"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

const (
	OpAdd      byte = 0x01
	OpMul      byte = 0x02
	OpSub      byte = 0x03
	OpDiv      byte = 0x04
	OpMod      byte = 0x06
	OpPush1    byte = 0x60
	OpJump     byte = 0x56
	OpJumpDest byte = 0x5B
	OpReturn   byte = 0xF3
	OpRevert   byte = 0xFD
	OpSload    byte = 0x54
	OpSstore   byte = 0x55
)

type ExecutionContext struct {
	Code       []byte
	PC         uint64
	Stack      *stack.Stack
	Memory     *memory.Memory
	Halted     bool
	ReturnData []byte
	Reverted   bool
	State      storage.State
	Address    storage.Address
}

type Handler func(*ExecutionContext) error

var jumpTable = [256]Handler{
	OpAdd: func(ctx *ExecutionContext) error {
		Add(ctx.Stack)
		return nil
	},
	OpMul: func(ctx *ExecutionContext) error {
		Mul(ctx.Stack)
		return nil
	},
	OpSub: func(ctx *ExecutionContext) error {
		Sub(ctx.Stack)
		return nil
	},
	OpDiv: func(ctx *ExecutionContext) error {
		Div(ctx.Stack)
		return nil
	},
	OpMod: func(ctx *ExecutionContext) error {
		Mod(ctx.Stack)
		return nil
	},
	OpPush1:    Push1,
	OpJump:     Jump,
	OpJumpDest: JumpDest,
	OpReturn:   Return,
	OpRevert:   Revert,
	OpSload:    SLoad,
	OpSstore:   SStore,
}

func Execute(opcode byte, ctx *ExecutionContext) error {
	handler := jumpTable[opcode]
	if handler == nil {
		return fmt.Errorf("unsupported opcode: 0x%02x", opcode)
	}

	return handler(ctx)
}

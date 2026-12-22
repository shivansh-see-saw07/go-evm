package opcodes

import (
	"fmt"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

const (
	OpAdd          byte = 0x01
	OpMul          byte = 0x02
	OpSub          byte = 0x03
	OpDiv          byte = 0x04
	OpMod          byte = 0x06
	OpLt           byte = 0x10
	OpEq           byte = 0x14
	OpIsZero       byte = 0x15
	OpAnd          byte = 0x16
	OpShl          byte = 0x1B
	OpShr          byte = 0x1C
	OpKeccak256    byte = 0x20
	OpAddress      byte = 0x30
	OpCaller       byte = 0x33
	OpCallValue    byte = 0x34
	OpPop          byte = 0x50
	OpMload        byte = 0x51
	OpMstore       byte = 0x52
	OpCallDataLoad byte = 0x35
	OpCallDataSize byte = 0x36
	OpCallDataCopy byte = 0x37
	OpPush1        byte = 0x60
	OpJump         byte = 0x56
	OpJumpi        byte = 0x57
	OpJumpDest     byte = 0x5B
	OpDup1         byte = 0x80
	OpSwap1        byte = 0x90
	OpReturn       byte = 0xF3
	OpRevert       byte = 0xFD
	OpSload        byte = 0x54
	OpSstore       byte = 0x55
	OpCreate       byte = 0xF0
	OpCall         byte = 0xF1
)

type GasMeter interface {
	Remaining() uint64
	Consume(uint64) error
	Refund(uint64)
}

type FrameRequest struct {
	Code      []byte
	GasLimit  uint64
	Address   storage.Address
	Caller    storage.Address
	CallValue storage.Word
	InputData []byte
	Depth     uint64
}

type FrameResult struct {
	ReturnData   []byte
	Reverted     bool
	GasUsed      uint64
	GasRemaining uint64
	Err          error
}

type FrameRunner func(FrameRequest) FrameResult

type ExecutionContext struct {
	Code       []byte
	PC         uint64
	Stack      *stack.Stack
	Memory     *memory.Memory
	Halted     bool
	ReturnData []byte
	Reverted   bool
	State      storage.JournaledState
	Address    storage.Address
	Caller     storage.Address
	CallValue  storage.Word
	InputData  []byte
	Depth      uint64
	Gas        GasMeter
	RunFrame   FrameRunner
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
	OpLt:           Lt,
	OpEq:           Eq,
	OpIsZero:       IsZero,
	OpAnd:          And,
	OpShl:          Shl,
	OpShr:          Shr,
	OpPush1:        Push1,
	OpPop:          Pop,
	OpJump:         Jump,
	OpJumpi:        Jumpi,
	OpJumpDest:     JumpDest,
	OpDup1:         Dup1,
	OpSwap1:        Swap1,
	OpKeccak256:    Keccak256,
	OpReturn:       Return,
	OpRevert:       Revert,
	OpSload:        SLoad,
	OpSstore:       SStore,
	OpAddress:      Address,
	OpCaller:       Caller,
	OpCallValue:    CallValue,
	OpMload:        MLoad,
	OpMstore:       MStore,
	OpCallDataLoad: CallDataLoad,
	OpCallDataSize: CallDataSize,
	OpCallDataCopy: CallDataCopy,
	OpCall:         Call,
	OpCreate:       Create,
}

func Execute(opcode byte, ctx *ExecutionContext) error {
	handler := jumpTable[opcode]
	if handler == nil {
		return fmt.Errorf("unsupported opcode: 0x%02x", opcode)
	}

	return handler(ctx)
}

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

type opcodeSpec struct {
	handler  Handler
	minStack int
	maxStack int
}

func makeOpcodeSpec(handler Handler, pops, pushes int) opcodeSpec {
	maxBefore := stack.MaxDepth - pushes + pops
	if maxBefore > stack.MaxDepth {
		maxBefore = stack.MaxDepth
	}
	return opcodeSpec{handler: handler, minStack: pops, maxStack: maxBefore}
}

var jumpTable = [256]opcodeSpec{
	OpAdd:          makeOpcodeSpec(func(ctx *ExecutionContext) error { return Add(ctx.Stack) }, 2, 1),
	OpMul:          makeOpcodeSpec(func(ctx *ExecutionContext) error { return Mul(ctx.Stack) }, 2, 1),
	OpSub:          makeOpcodeSpec(func(ctx *ExecutionContext) error { return Sub(ctx.Stack) }, 2, 1),
	OpDiv:          makeOpcodeSpec(func(ctx *ExecutionContext) error { return Div(ctx.Stack) }, 2, 1),
	OpMod:          makeOpcodeSpec(func(ctx *ExecutionContext) error { return Mod(ctx.Stack) }, 2, 1),
	OpLt:           makeOpcodeSpec(Lt, 2, 1),
	OpEq:           makeOpcodeSpec(Eq, 2, 1),
	OpIsZero:       makeOpcodeSpec(IsZero, 1, 1),
	OpAnd:          makeOpcodeSpec(And, 2, 1),
	OpShl:          makeOpcodeSpec(Shl, 2, 1),
	OpShr:          makeOpcodeSpec(Shr, 2, 1),
	OpPush1:        makeOpcodeSpec(Push1, 0, 1),
	OpPop:          makeOpcodeSpec(Pop, 1, 0),
	OpJump:         makeOpcodeSpec(Jump, 1, 0),
	OpJumpi:        makeOpcodeSpec(Jumpi, 2, 0),
	OpJumpDest:     makeOpcodeSpec(JumpDest, 0, 0),
	OpDup1:         makeOpcodeSpec(Dup1, 1, 2),
	OpSwap1:        makeOpcodeSpec(Swap1, 2, 2),
	OpKeccak256:    makeOpcodeSpec(Keccak256, 2, 1),
	OpReturn:       makeOpcodeSpec(Return, 2, 0),
	OpRevert:       makeOpcodeSpec(Revert, 2, 0),
	OpSload:        makeOpcodeSpec(SLoad, 1, 1),
	OpSstore:       makeOpcodeSpec(SStore, 2, 0),
	OpAddress:      makeOpcodeSpec(Address, 0, 1),
	OpCaller:       makeOpcodeSpec(Caller, 0, 1),
	OpCallValue:    makeOpcodeSpec(CallValue, 0, 1),
	OpMload:        makeOpcodeSpec(MLoad, 1, 1),
	OpMstore:       makeOpcodeSpec(MStore, 2, 0),
	OpCallDataLoad: makeOpcodeSpec(CallDataLoad, 1, 1),
	OpCallDataSize: makeOpcodeSpec(CallDataSize, 0, 1),
	OpCallDataCopy: makeOpcodeSpec(CallDataCopy, 3, 0),
	OpCall:         makeOpcodeSpec(Call, 7, 1),
	OpCreate:       makeOpcodeSpec(Create, 3, 1),
}

func validateStackDepth(opcode byte, depth int) error {
	spec := jumpTable[opcode]
	if spec.handler == nil {
		return fmt.Errorf("unsupported opcode: 0x%02x", opcode)
	}
	if depth < spec.minStack {
		return fmt.Errorf("opcode 0x%02x: %w", opcode, stack.ErrUnderflow)
	}
	if depth > spec.maxStack {
		return fmt.Errorf("opcode 0x%02x: %w", opcode, stack.ErrOverflow)
	}
	return nil
}

func Execute(opcode byte, ctx *ExecutionContext) error {
	spec := jumpTable[opcode]
	if spec.handler == nil {
		return fmt.Errorf("unsupported opcode: 0x%02x", opcode)
	}
	if err := validateStackDepth(opcode, ctx.Stack.Len()); err != nil {
		return err
	}

	return spec.handler(ctx)
}

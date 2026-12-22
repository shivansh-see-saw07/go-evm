package core

import (
	"fmt"

	"github.com/shivansh-see-saw07/go-evm/internal/gas"
	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type ExecutionResult struct {
	Stack          *stack.Stack
	ReturnData     []byte
	Reverted       bool
	Failed         bool
	GasUsed        uint64
	GasRemaining   uint64
	CreatedAddress storage.Address
	Created        bool
}

const defaultGasLimit uint64 = 1_000_000

func Run(code []byte) (*ExecutionResult, error) {
	return RunWithGas(code, defaultGasLimit)
}

func RunWithGas(code []byte, gasLimit uint64) (*ExecutionResult, error) {
	return RunWithState(code, gasLimit, storage.NewMemoryState(), storage.Address{})
}

func RunWithState(
	code []byte,
	gasLimit uint64,
	state storage.JournaledState,
	address storage.Address,
) (*ExecutionResult, error) {
	if state == nil {
		return nil, fmt.Errorf("state cannot be nil")
	}

	return runFrame(opcodes.FrameRequest{
		Code:     code,
		GasLimit: gasLimit,
		Address:  address,
	}, state)
}

func runFrame( // a frame is one running piece of evm code the top-level transaction , or code invoked by call or create
	frame opcodes.FrameRequest,
	state storage.JournaledState, // this function creates a new stack and memory for the frame a child gets its own temporary working space
) (*ExecutionResult, error) {
	frameSnapshot := state.Snapshot()
	ctx := &opcodes.ExecutionContext{
		Code:      append([]byte(nil), frame.Code...),
		Stack:     stack.NewStack(),
		Memory:    memory.NewMemory(),
		State:     state,
		Address:   frame.Address,
		Caller:    frame.Caller,
		CallValue: frame.CallValue,
		InputData: append([]byte(nil), frame.InputData...),
		Depth:     frame.Depth,
	}
	meter := gas.NewMeter(frame.GasLimit)
	ctx.Gas = meter
	ctx.RunFrame = func(child opcodes.FrameRequest) opcodes.FrameResult { // callback hain used by the opcodes to ask the interpreter to run the child code , opcode package now doesn't need to implement the interpreter loop khud se
		result, err := runFrame(child, state)
		if result == nil {
			return opcodes.FrameResult{Err: err, GasRemaining: child.GasLimit}
		}
		return opcodes.FrameResult{
			ReturnData:   result.ReturnData,
			Reverted:     result.Reverted,
			GasUsed:      result.GasUsed,
			GasRemaining: result.GasRemaining,
			Err:          err,
		}
	}

	for ctx.PC < uint64(len(ctx.Code)) && !ctx.Halted {
		opcodePC := ctx.PC
		opcode := ctx.Code[ctx.PC]
		ctx.PC++

		if cost, ok := gas.OpcodeCost(opcode); ok {
			if err := meter.Consume(cost); err != nil {
				result := resultFromContext(ctx, meter)
				result.Failed = true
				if rollbackErr := state.RevertToSnapshot(frameSnapshot); rollbackErr != nil {
					return result, fmt.Errorf("out of gas at pc %d and failed to revert frame: %w", opcodePC, rollbackErr)
				}
				return result, fmt.Errorf(
					"out of gas at pc %d (opcode 0x%02x): %w",
					opcodePC,
					opcode,
					err,
				)
			}
		}

		if err := opcodes.Execute(opcode, ctx); err != nil {
			if remaining := meter.Remaining(); remaining > 0 {
				_ = meter.Consume(remaining)
			}
			result := resultFromContext(ctx, meter)
			result.Failed = true
			if rollbackErr := state.RevertToSnapshot(frameSnapshot); rollbackErr != nil {
				return result, fmt.Errorf("execution failed at pc %d and failed to revert frame: %w", opcodePC, rollbackErr)
			}
			return result, fmt.Errorf(
				"execution failed at pc %d (opcode 0x%02x): %w",
				opcodePC,
				opcode,
				err,
			)
		}
	}

	result := resultFromContext(ctx, meter)
	if ctx.Reverted {
		result.Failed = true
		if err := state.RevertToSnapshot(frameSnapshot); err != nil {
			return result, fmt.Errorf("revert frame state: %w", err)
		}
		return result, nil
	}
	if err := state.CommitSnapshot(frameSnapshot); err != nil {
		return result, fmt.Errorf("commit frame state: %w", err)
	}
	return result, nil
}

func resultFromContext(ctx *opcodes.ExecutionContext, meter *gas.Meter) *ExecutionResult {
	return &ExecutionResult{
		Stack:        ctx.Stack,
		ReturnData:   append([]byte(nil), ctx.ReturnData...),
		Reverted:     ctx.Reverted,
		GasUsed:      meter.Used(),
		GasRemaining: meter.Remaining(),
	}
}

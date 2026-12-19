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
	Stack        *stack.Stack
	ReturnData   []byte
	Reverted     bool
	GasUsed      uint64
	GasRemaining uint64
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
	state storage.State,
	address storage.Address,
) (*ExecutionResult, error) {
	if state == nil {
		return nil, fmt.Errorf("state cannot be nil")
	}

	ctx := &opcodes.ExecutionContext{ // to run this shit with state I had to refactor this and delegate this function to a new  RunWithState one fml
		Code:    code,
		Stack:   stack.NewStack(),
		Memory:  memory.NewMemory(),
		State:   state,
		Address: address, // praying ts works atp
	}
	meter := gas.NewMeter(gasLimit)

	for ctx.PC < uint64(len(ctx.Code)) && !ctx.Halted {
		opcodePC := ctx.PC
		opcode := ctx.Code[ctx.PC]
		ctx.PC++

		if cost, ok := gas.OpcodeCost(opcode); ok {
			if err := meter.Consume(cost); err != nil {
				return resultFromContext(ctx, meter), fmt.Errorf(
					"out of gas at pc %d (opcode 0x%02x): %w",
					opcodePC,
					opcode,
					err,
				)
			}
		}

		if err := opcodes.Execute(opcode, ctx); err != nil {
			return resultFromContext(ctx, meter), fmt.Errorf(
				"execution failed at pc %d (opcode 0x%02x): %w",
				opcodePC,
				opcode,
				err,
			)
		}
	}

	return resultFromContext(ctx, meter), nil
}

func resultFromContext(ctx *opcodes.ExecutionContext, meter *gas.Meter) *ExecutionResult {
	return &ExecutionResult{
		Stack:        ctx.Stack,
		ReturnData:   ctx.ReturnData,
		Reverted:     ctx.Reverted,
		GasUsed:      meter.Used(),
		GasRemaining: meter.Remaining(),
	}
}

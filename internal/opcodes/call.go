package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/precompile"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

const maxCallDepth = 1024

// Call implements CALL using a frame runner supplied by the execution core.
func Call(ctx *ExecutionContext) error {
	gasArg, err := popStackValue(ctx.Stack, "CALL gas")
	if err != nil {
		return err
	}
	targetArg, err := popStackValue(ctx.Stack, "CALL target")
	if err != nil {
		return err
	}
	valueArg, err := popStackValue(ctx.Stack, "CALL value")
	if err != nil {
		return err
	}
	inputOffsetArg, err := popStackValue(ctx.Stack, "CALL input offset")
	if err != nil {
		return err
	}
	inputSizeArg, err := popStackValue(ctx.Stack, "CALL input size")
	if err != nil {
		return err
	}
	outputOffsetArg, err := popStackValue(ctx.Stack, "CALL output offset")
	if err != nil {
		return err
	}
	outputSizeArg, err := popStackValue(ctx.Stack, "CALL output size")
	if err != nil {
		return err
	}

	gasLimit := ^uint64(0)
	if gas, overflow := gasArg.Uint64WithOverflow(); !overflow {
		gasLimit = gas
	}
	inputSize, err := stackUint64(inputSizeArg, "CALL input size")
	if err != nil {
		return err
	}
	inputOffset := uint64(0)
	if inputSize > 0 {
		inputOffset, err = stackUint64(inputOffsetArg, "CALL input offset")
		if err != nil {
			return err
		}
		if err := validateMemoryRange(inputOffset, inputSize); err != nil {
			return fmt.Errorf("CALL input: %w", err)
		}
	}
	outputSize, err := stackUint64(outputSizeArg, "CALL output size")
	if err != nil {
		return err
	}
	outputOffset := uint64(0)
	if outputSize > 0 {
		outputOffset, err = stackUint64(outputOffsetArg, "CALL output offset")
		if err != nil {
			return err
		}
		if err := validateMemoryRange(outputOffset, outputSize); err != nil {
			return fmt.Errorf("CALL output: %w", err)
		}
	}
	if err := expandMemory(ctx,
		memoryRange{offset: inputOffset, size: inputSize},
		memoryRange{offset: outputOffset, size: outputSize},
	); err != nil {
		return fmt.Errorf("CALL memory: %w", err)
	}
	if ctx.State == nil {
		return fmt.Errorf("CALL: state is unavailable")
	}
	if ctx.Memory == nil || ctx.Stack == nil {
		return fmt.Errorf("CALL: memory or stack is unavailable")
	}

	target := addressFromUint256(targetArg)
	value := wordFromUint256(valueArg)
	ctx.ReturnData = nil
	if ctx.Depth >= maxCallDepth {
		return pushStackValue(ctx.Stack, uint256.Int{}, "CALL result")
	}

	code, err := ctx.State.GetCode(target)
	if err != nil {
		return fmt.Errorf("CALL get target code: %w", err)
	}
	input := ctx.Memory.Get(inputOffset, inputSize)

	if ctx.Gas == nil {
		return fmt.Errorf("CALL: gas meter is unavailable")
	}
	if ctx.RunFrame == nil && !precompile.IsPrecompile(target) {
		return fmt.Errorf("CALL: frame runner is unavailable")
	}

	if value != (storage.Word{}) {
		if err := ctx.Gas.Consume(9_000); err != nil {
			return fmt.Errorf("CALL value-transfer gas: %w", err)
		}
		targetNonce, err := ctx.State.GetNonce(target)
		if err != nil {
			return fmt.Errorf("CALL read target nonce: %w", err)
		}
		targetBalance, err := ctx.State.GetBalance(target)
		if err != nil {
			return fmt.Errorf("CALL read target balance: %w", err)
		}
		if targetNonce == 0 && len(code) == 0 && targetBalance == (storage.Word{}) && !precompile.IsPrecompile(target) {
			if err := ctx.Gas.Consume(25_000); err != nil {
				return fmt.Errorf("CALL new-account gas: %w", err)
			}
		}
	}

	snapshot := ctx.State.Snapshot()
	transferred, err := transferValue(ctx.State, ctx.Address, target, value)
	if err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CALL transfer value: %w", err))
	}
	if !transferred {
		if err := ctx.State.RevertToSnapshot(snapshot); err != nil {
			return fmt.Errorf("CALL revert insufficient transfer snapshot: %w", err)
		}
		return pushStackValue(ctx.Stack, uint256.Int{}, "CALL result")
	}

	forwardedGas := capChildGas(gasLimit, ctx.Gas.Remaining())
	if err := ctx.Gas.Consume(forwardedGas); err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CALL reserve child gas: %w", err))
	}
	childGas := forwardedGas
	if value != (storage.Word{}) {
		childGas += 2_300
	}

	output, gasUsed, handled, precompileErr := precompile.Execute(target, input, childGas)
	var result FrameResult
	if handled {
		result = FrameResult{
			ReturnData:   output,
			GasUsed:      gasUsed,
			GasRemaining: childGas - gasUsed,
			Err:          precompileErr,
		}
	} else {
		result = ctx.RunFrame(FrameRequest{
			Code:      append([]byte(nil), code...),
			GasLimit:  childGas,
			Address:   target,
			Caller:    ctx.Address,
			CallValue: value,
			InputData: append([]byte(nil), input...),
			Depth:     ctx.Depth + 1,
		})
	}
	refundChildGas(ctx.Gas, forwardedGas, result.GasRemaining)
	ctx.ReturnData = append([]byte(nil), result.ReturnData...)

	if result.Err != nil || result.Reverted {
		if err := ctx.State.RevertToSnapshot(snapshot); err != nil {
			return fmt.Errorf("CALL revert child state: %w", err)
		}
	} else if err := ctx.State.CommitSnapshot(snapshot); err != nil {
		return fmt.Errorf("CALL commit child state: %w", err)
	}

	copySize := uint64(len(result.ReturnData))
	if copySize > outputSize {
		copySize = outputSize
	}
	if copySize > 0 {
		ctx.Memory.Set(outputOffset, copySize, result.ReturnData[:copySize])
	}
	if result.Err == nil && !result.Reverted {
		return pushStackValue(ctx.Stack, uint256.Int{1}, "CALL result")
	}
	return pushStackValue(ctx.Stack, uint256.Int{}, "CALL result")
}

func capChildGas(requested, remaining uint64) uint64 {
	cap := remaining - remaining/64
	if requested < cap {
		return requested
	}
	return cap
}

func refundChildGas(gas GasMeter, forwarded, remaining uint64) {
	if remaining > forwarded {
		remaining = forwarded
	}
	gas.Refund(remaining)
}

func transferValue(state storage.JournaledState, from, to storage.Address, value storage.Word) (bool, error) {
	var amount uint256.Int
	amount.SetBytes(value[:])
	if amount.IsZero() {
		return true, nil
	}

	fromBalance, err := state.GetBalance(from)
	if err != nil {
		return false, err
	}
	var fromAmount uint256.Int
	fromAmount.SetBytes(fromBalance[:])
	if fromAmount.Cmp(&amount) < 0 {
		return false, nil
	}
	if from == to {
		return true, nil
	}
	toBalance, err := state.GetBalance(to)
	if err != nil {
		return false, err
	}
	var toAmount uint256.Int
	toAmount.SetBytes(toBalance[:])
	newTo, overflow := new(uint256.Int).AddOverflow(&toAmount, &amount)
	if overflow {
		return false, nil
	}
	fromAmount.Sub(&fromAmount, &amount)
	if err := state.SetBalance(from, wordFromUint256(fromAmount)); err != nil {
		return false, err
	}
	if err := state.SetBalance(to, wordFromUint256(*newTo)); err != nil {
		return false, err
	}
	return true, nil
}

func stackUint64(value uint256.Int, name string) (uint64, error) {
	result, overflow := value.Uint64WithOverflow()
	if overflow {
		return 0, fmt.Errorf("%s does not fit uint64", name)
	}
	return result, nil
}

func validateMemoryRange(offset, size uint64) error {
	maxInt := uint64(^uint(0) >> 1)
	if size > maxInt || offset > maxInt-size {
		return fmt.Errorf("memory range does not fit int")
	}
	return nil
}

func addressFromUint256(value uint256.Int) storage.Address {
	word := value.Bytes32()
	var address storage.Address
	copy(address[:], word[len(word)-len(address):])
	return address
}

func rollbackState(state storage.JournaledState, snapshot storage.SnapshotID, cause error) error {
	if err := state.RevertToSnapshot(snapshot); err != nil {
		return fmt.Errorf("%v; additionally failed to revert state: %w", cause, err)
	}
	return cause
}

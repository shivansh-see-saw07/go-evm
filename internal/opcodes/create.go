package opcodes

import (
	"fmt"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
	"github.com/shivansh-see-saw07/go-evm/internal/utils"
)

// Create executes init code in a child frame and installs its returned runtime code.
func Create(ctx *ExecutionContext) error {
	valueArg, err := popStackValue(ctx.Stack, "CREATE value")
	if err != nil {
		return err
	}
	offsetArg, err := popStackValue(ctx.Stack, "CREATE init-code offset")
	if err != nil {
		return err
	}
	sizeArg, err := popStackValue(ctx.Stack, "CREATE init-code size")
	if err != nil {
		return err
	}

	size, err := stackUint64(sizeArg, "CREATE init-code size")
	if err != nil {
		return err
	}
	offset := uint64(0)
	if size > 0 {
		offset, err = stackUint64(offsetArg, "CREATE init-code offset")
		if err != nil {
			return err
		}
		if err := validateMemoryRange(offset, size); err != nil {
			return fmt.Errorf("CREATE init code: %w", err)
		}
	}
	if err := expandMemory(ctx, memoryRange{offset: offset, size: size}); err != nil {
		return fmt.Errorf("CREATE init code: %w", err)
	}
	if ctx.State == nil {
		return fmt.Errorf("CREATE: state is unavailable")
	}
	if ctx.Memory == nil || ctx.Stack == nil {
		return fmt.Errorf("CREATE: memory or stack is unavailable")
	}
	if ctx.Depth >= maxCallDepth {
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}

	value := wordFromUint256(valueArg)
	creatorBalance, err := ctx.State.GetBalance(ctx.Address)
	if err != nil {
		return fmt.Errorf("CREATE read creator balance: %w", err)
	}
	var creatorAmount, createValue uint256.Int
	creatorAmount.SetBytes(creatorBalance[:])
	createValue.SetBytes(value[:])
	if creatorAmount.Cmp(&createValue) < 0 {
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}

	creatorNonce, err := ctx.State.GetNonce(ctx.Address)
	if err != nil {
		return fmt.Errorf("CREATE get creator nonce: %w", err)
	}
	if creatorNonce == ^uint64(0) {
		return fmt.Errorf("CREATE creator nonce overflows uint64")
	}
	createdAddress := utils.CreateAddress(ctx.Address, creatorNonce)
	if err := incrementCreatorNonce(ctx.State, ctx.Address, creatorNonce+1); err != nil {
		return err
	}

	ctx.ReturnData = nil
	nonce, err := ctx.State.GetNonce(createdAddress)
	if err != nil {
		return fmt.Errorf("CREATE check created-account nonce: %w", err)
	}
	code, err := ctx.State.GetCode(createdAddress)
	if err != nil {
		return fmt.Errorf("CREATE check created-account code: %w", err)
	}
	if nonce != 0 || len(code) != 0 {
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}
	if ctx.Gas == nil {
		return fmt.Errorf("CREATE: gas meter is unavailable")
	}
	if ctx.RunFrame == nil {
		return fmt.Errorf("CREATE: frame runner is unavailable")
	}

	initCode := ctx.Memory.Get(offset, size)
	snapshot := ctx.State.Snapshot()
	if err := ctx.State.SetNonce(createdAddress, 1); err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CREATE initialize account nonce: %w", err))
	}
	if err := ctx.State.SetCode(createdAddress, nil); err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CREATE initialize account code: %w", err))
	}
	transferred, err := transferValue(ctx.State, ctx.Address, createdAddress, value)
	if err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CREATE transfer value: %w", err))
	}
	if !transferred {
		if err := ctx.State.RevertToSnapshot(snapshot); err != nil {
			return fmt.Errorf("CREATE revert insufficient-value state: %w", err)
		}
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}

	forwardedGas := ctx.Gas.Remaining() - ctx.Gas.Remaining()/64
	if err := ctx.Gas.Consume(forwardedGas); err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CREATE reserve init-code gas: %w", err))
	}
	result := ctx.RunFrame(FrameRequest{
		Code:      append([]byte(nil), initCode...),
		GasLimit:  forwardedGas,
		Address:   createdAddress,
		Caller:    ctx.Address,
		CallValue: value,
		Depth:     ctx.Depth + 1,
	})

	if result.Err != nil || result.Reverted {
		ctx.ReturnData = append([]byte(nil), result.ReturnData...)
		refundChildGas(ctx.Gas, forwardedGas, result.GasRemaining)
		if err := ctx.State.RevertToSnapshot(snapshot); err != nil {
			return fmt.Errorf("CREATE revert failed init code: %w", err)
		}
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}

	if uint64(len(result.ReturnData)) > 24_576 {
		ctx.ReturnData = nil
		if err := ctx.State.RevertToSnapshot(snapshot); err != nil {
			return fmt.Errorf("CREATE revert oversized runtime code: %w", err)
		}
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}
	if uint64(len(result.ReturnData)) > ^uint64(0)/200 {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CREATE runtime code deposit cost overflows uint64"))
	}
	depositCost := uint64(len(result.ReturnData)) * 200
	if result.GasRemaining < depositCost {
		ctx.ReturnData = nil
		if err := ctx.State.RevertToSnapshot(snapshot); err != nil {
			return fmt.Errorf("CREATE revert runtime-code deposit out of gas: %w", err)
		}
		return pushStackValue(ctx.Stack, uint256.Int{}, "CREATE result")
	}
	refundChildGas(ctx.Gas, forwardedGas, result.GasRemaining-depositCost)
	if err := ctx.State.SetCode(createdAddress, result.ReturnData); err != nil {
		return rollbackState(ctx.State, snapshot, fmt.Errorf("CREATE install runtime code: %w", err))
	}
	if err := ctx.State.CommitSnapshot(snapshot); err != nil {
		return fmt.Errorf("CREATE commit created account: %w", err)
	}

	ctx.ReturnData = nil
	var addressWord uint256.Int
	addressWord.SetBytes(createdAddress[:])
	return pushStackValue(ctx.Stack, addressWord, "CREATE result")
}

func incrementCreatorNonce(state storage.JournaledState, creator storage.Address, nonce uint64) error {
	snapshot := state.Snapshot()
	if err := state.SetNonce(creator, nonce); err != nil {
		return rollbackState(state, snapshot, fmt.Errorf("CREATE increment creator nonce: %w", err))
	}
	if err := state.CommitSnapshot(snapshot); err != nil {
		return fmt.Errorf("CREATE commit creator nonce: %w", err)
	}
	return nil
}

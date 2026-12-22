package core

import (
	"fmt"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/gas"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/precompile"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
	"github.com/shivansh-see-saw07/go-evm/internal/utils"
)

type Transaction struct {
	From     storage.Address
	To       *storage.Address
	Nonce    uint64
	Value    storage.Word
	GasLimit uint64
	Data     []byte
}

// ProcessTransaction applies one simplified transaction. Gas fees and intrinsic
// transaction gas are intentionally not modeled yet.
func ProcessTransaction(
	state storage.JournaledState,
	tx Transaction,
) (*ExecutionResult, error) {
	if state == nil {
		return nil, fmt.Errorf("state cannot be nil")
	}

	currentNonce, err := state.GetNonce(tx.From)
	if err != nil {
		return nil, fmt.Errorf("read sender nonce: %w", err)
	}
	if currentNonce != tx.Nonce {
		return nil, fmt.Errorf("transaction nonce %d does not match sender nonce %d", tx.Nonce, currentNonce)
	}
	if tx.Nonce == ^uint64(0) {
		return nil, fmt.Errorf("sender nonce cannot be incremented")
	}

	senderBalance, err := state.GetBalance(tx.From)
	if err != nil {
		return nil, fmt.Errorf("read sender balance: %w", err)
	}
	var senderAmount, transactionAmount uint256.Int
	senderAmount.SetBytes(senderBalance[:])
	transactionAmount.SetBytes(tx.Value[:])
	if senderAmount.Cmp(&transactionAmount) < 0 {
		return nil, fmt.Errorf("sender has insufficient balance for transaction value")
	}

	var target storage.Address
	var targetCode []byte
	if tx.To != nil {
		target = *tx.To
		targetCode, err = state.GetCode(target)
		if err != nil {
			return nil, fmt.Errorf("read target code: %w", err)
		}
	} else {
		target = utils.CreateAddress(tx.From, tx.Nonce)
	}

	txSnapshot := state.Snapshot()
	if err := state.SetNonce(tx.From, tx.Nonce+1); err != nil {
		return nil, rollbackTransaction(state, txSnapshot, fmt.Errorf("increment sender nonce: %w", err))
	}
	executionSnapshot := state.Snapshot()

	var result *ExecutionResult
	var executionErr error
	if tx.To != nil {
		transferred, err := transferTransactionValue(state, tx.From, target, tx.Value)
		if err != nil {
			return nil, rollbackTransaction(state, txSnapshot, fmt.Errorf("transfer transaction value: %w", err))
		}
		if !transferred {
			return nil, rollbackTransaction(state, txSnapshot, fmt.Errorf("transaction value transfer is not representable"))
		}

		if output, gasUsed, handled, err := precompile.Execute(target, tx.Data, tx.GasLimit); handled {
			result = &ExecutionResult{
				ReturnData:   output,
				GasUsed:      gasUsed,
				GasRemaining: tx.GasLimit - gasUsed,
			}
			executionErr = err
		} else {
			result, executionErr = runFrame(opcodes.FrameRequest{
				Code:      targetCode,
				GasLimit:  tx.GasLimit,
				Address:   target,
				Caller:    tx.From,
				CallValue: tx.Value,
				InputData: tx.Data,
			}, state)
		}
	} else {
		result, executionErr = runCreateTransaction(state, tx, target)
	}

	if result == nil {
		result = &ExecutionResult{}
	}
	if executionErr != nil || result.Reverted {
		result.Failed = true
		if err := state.RevertToSnapshot(executionSnapshot); err != nil {
			return result, rollbackTransaction(state, txSnapshot, fmt.Errorf("revert transaction execution: %w", err))
		}
	} else if err := state.CommitSnapshot(executionSnapshot); err != nil {
		return result, rollbackTransaction(state, txSnapshot, fmt.Errorf("commit transaction execution: %w", err))
	}

	if err := state.CommitSnapshot(txSnapshot); err != nil {
		return result, fmt.Errorf("commit transaction nonce: %w", err)
	}
	return result, executionErr
}

func runCreateTransaction(
	state storage.JournaledState,
	tx Transaction,
	createdAddress storage.Address,
) (*ExecutionResult, error) {
	createdNonce, err := state.GetNonce(createdAddress)
	if err != nil {
		return nil, fmt.Errorf("read created-account nonce: %w", err)
	}
	createdCode, err := state.GetCode(createdAddress)
	if err != nil {
		return nil, fmt.Errorf("read created-account code: %w", err)
	}
	if createdNonce != 0 || len(createdCode) != 0 {
		return &ExecutionResult{Reverted: true}, nil
	}

	if err := state.SetNonce(createdAddress, 1); err != nil {
		return nil, fmt.Errorf("initialize created-account nonce: %w", err)
	}
	transferred, err := transferTransactionValue(state, tx.From, createdAddress, tx.Value)
	if err != nil {
		return nil, fmt.Errorf("transfer creation value: %w", err)
	}
	if !transferred {
		return &ExecutionResult{Reverted: true}, nil
	}

	result, err := runFrame(opcodes.FrameRequest{
		Code:      tx.Data,
		GasLimit:  tx.GasLimit,
		Address:   createdAddress,
		Caller:    tx.From,
		CallValue: tx.Value,
	}, state)
	if result == nil {
		return nil, err
	}
	if err != nil || result.Reverted {
		return result, err
	}

	if uint64(len(result.ReturnData)) > 24_576 {
		result.GasUsed = tx.GasLimit
		result.GasRemaining = 0
		result.Reverted = true
		return result, fmt.Errorf("created runtime code exceeds 24576 bytes")
	}
	depositCost := uint64(len(result.ReturnData)) * 200
	if result.GasRemaining < depositCost {
		result.GasUsed += result.GasRemaining
		result.GasRemaining = 0
		result.Reverted = true
		return result, gas.ErrOutOfGas
	}
	result.GasUsed += depositCost
	result.GasRemaining -= depositCost
	if err := state.SetCode(createdAddress, result.ReturnData); err != nil {
		return result, fmt.Errorf("install created runtime code: %w", err)
	}

	result.CreatedAddress = createdAddress
	result.Created = true
	result.ReturnData = nil
	return result, nil
}

func transferTransactionValue(
	state storage.JournaledState,
	from, to storage.Address,
	value storage.Word,
) (bool, error) {
	var amount uint256.Int
	amount.SetBytes(value[:])
	if amount.IsZero() || from == to {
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
	newFrom := storage.Word(fromAmount.Bytes32())
	newToWord := storage.Word(newTo.Bytes32())
	if err := state.SetBalance(from, newFrom); err != nil {
		return false, err
	}
	if err := state.SetBalance(to, newToWord); err != nil {
		return false, err
	}
	return true, nil
}

func rollbackTransaction(state storage.JournaledState, snapshot storage.SnapshotID, cause error) error {
	if err := state.RevertToSnapshot(snapshot); err != nil {
		return fmt.Errorf("%v; additionally failed to revert transaction state: %w", cause, err)
	}
	return cause
}

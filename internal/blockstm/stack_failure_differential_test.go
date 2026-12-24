package blockstm

import (
	"errors"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestStackUnderflowFailureMatchesSerialExecution(t *testing.T) {
	failedSender := storage.Address{19: 1}
	otherSender := storage.Address{19: 2}
	contract := storage.Address{19: 32}
	recipient := storage.Address{19: 33}
	slot := storage.Word{31: 1}
	contractCode := []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
		opcodes.OpPop,
	}
	transactions := []core.Transaction{
		{From: failedSender, To: &contract, Nonce: 0, Value: storage.Word{31: 10}, GasLimit: 30_000},
		{From: otherSender, To: &recipient, Nonce: 0, Value: storage.Word{31: 7}, GasLimit: 30_000},
	}
	newState := func() *storage.MemoryState {
		state := storage.NewMemoryState()
		for _, account := range []storage.Address{failedSender, otherSender} {
			if err := state.SetBalance(account, storage.Word{31: 100}); err != nil {
				t.Fatal(err)
			}
		}
		if err := state.SetCode(contract, contractCode); err != nil {
			t.Fatal(err)
		}
		return state
	}

	serialState := newState()
	serialResults := make([]*core.ExecutionResult, len(transactions))
	serialErrors := make([]error, len(transactions))
	for index, transaction := range transactions {
		serialResults[index], serialErrors[index] = core.ProcessTransaction(serialState, transaction)
		if serialResults[index] == nil {
			t.Fatalf("serial transaction %d returned no result: %v", index, serialErrors[index])
		}
	}
	if !errors.Is(serialErrors[0], stack.ErrUnderflow) {
		t.Fatalf("serial failed transaction error = %v, want stack underflow", serialErrors[0])
	}
	if serialErrors[1] != nil {
		t.Fatalf("serial successful transaction error = %v, want nil", serialErrors[1])
	}

	parallelState := newState()
	parallelResult, err := ExecuteBlock(parallelState, transactions, 2)
	if err != nil {
		t.Fatalf("ExecuteBlock: %v", err)
	}
	if len(parallelResult.TransactionErrors) != len(serialErrors) {
		t.Fatalf("parallel transaction-error count = %d, want %d", len(parallelResult.TransactionErrors), len(serialErrors))
	}
	for index := range serialResults {
		if parallelResult.Transactions[index].Failed != serialResults[index].Failed ||
			parallelResult.Transactions[index].GasUsed != serialResults[index].GasUsed ||
			parallelResult.Transactions[index].GasRemaining != serialResults[index].GasRemaining {
			t.Errorf("transaction %d result differs: parallel=%+v serial=%+v", index, parallelResult.Transactions[index], serialResults[index])
		}
		if errors.Is(parallelResult.TransactionErrors[index], stack.ErrUnderflow) != errors.Is(serialErrors[index], stack.ErrUnderflow) {
			t.Errorf("transaction %d error differs: parallel=%v serial=%v", index, parallelResult.TransactionErrors[index], serialErrors[index])
		}
	}
	if !parallelResult.Transactions[0].Failed || parallelResult.Transactions[0].GasUsed != transactions[0].GasLimit {
		t.Fatalf("failed transaction result = %+v, want failure consuming all %d gas", parallelResult.Transactions[0], transactions[0].GasLimit)
	}

	for _, state := range []*storage.MemoryState{serialState, parallelState} {
		assertBalance(t, state, failedSender, 100)
		assertBalance(t, state, contract, 0)
		assertBalance(t, state, otherSender, 93)
		assertBalance(t, state, recipient, 7)
		assertNonce(t, state, failedSender, 1)
		assertNonce(t, state, otherSender, 1)
		stored, err := state.GetStorage(contract, slot)
		if err != nil {
			t.Fatal(err)
		}
		if stored != (storage.Word{}) {
			t.Fatalf("failed frame left storage value %x", stored)
		}
	}
}

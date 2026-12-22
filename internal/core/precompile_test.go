package core

import (
	"bytes"
	"errors"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/precompile"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestProcessTransactionExecutesIdentityPrecompile(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	to := storage.Address{19: 4}
	if err := state.SetBalance(from, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}
	input := []byte{0xDE, 0xAD, 0xBE, 0xEF}

	result, err := ProcessTransaction(state, Transaction{
		From: from, To: &to, Nonce: 0, GasLimit: 1_000, Data: input,
	})
	if err != nil {
		t.Fatalf("ProcessTransaction returned error: %v", err)
	}
	if !bytes.Equal(result.ReturnData, input) {
		t.Fatalf("return data = %x, want %x", result.ReturnData, input)
	}
	if result.GasUsed != 18 || result.GasRemaining != 982 {
		t.Fatalf("gas used/remaining = %d/%d, want 18/982", result.GasUsed, result.GasRemaining)
	}
	if result.Failed {
		t.Fatal("successful precompile transaction was marked failed")
	}
	nonce, err := state.GetNonce(from)
	if err != nil {
		t.Fatal(err)
	}
	if nonce != 1 {
		t.Fatalf("sender nonce = %d, want 1", nonce)
	}
}

func TestProcessTransactionIdentityOutOfGasKeepsNonceAndRevertsValue(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	to := storage.Address{19: 4}
	if err := state.SetBalance(from, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessTransaction(state, Transaction{
		From: from, To: &to, Nonce: 0, Value: storage.Word{31: 2}, GasLimit: 17, Data: []byte{0x01},
	})
	if !errors.Is(err, precompile.ErrOutOfGas) {
		t.Fatalf("error = %v, want precompile.ErrOutOfGas", err)
	}
	if result == nil || !result.Failed || result.GasUsed != 17 {
		t.Fatalf("result = %+v, want failed result using all 17 gas", result)
	}

	nonce, err := state.GetNonce(from)
	if err != nil {
		t.Fatal(err)
	}
	if nonce != 1 {
		t.Fatalf("sender nonce = %d, want 1", nonce)
	}
	fromBalance, err := state.GetBalance(from)
	if err != nil {
		t.Fatal(err)
	}
	toBalance, err := state.GetBalance(to)
	if err != nil {
		t.Fatal(err)
	}
	if fromBalance != (storage.Word{31: 10}) || toBalance != (storage.Word{}) {
		t.Fatalf("balances after failed execution: sender=%v precompile=%v", fromBalance, toBalance)
	}
}

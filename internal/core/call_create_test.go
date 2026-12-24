package core

import (
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
	"github.com/shivansh-see-saw07/go-evm/internal/utils"
)

func TestRunCallsChildContract(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{19: 1}
	target := storage.Address{19: 32}
	childCode := []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
	}
	if err := state.SetCode(target, childCode); err != nil {
		t.Fatal(err)
	}

	callerCode := []byte{
		opcodes.OpPush1, 0, // output size
		opcodes.OpPush1, 0, // output offset
		opcodes.OpPush1, 0, // input size
		opcodes.OpPush1, 0, // input offset
		opcodes.OpPush1, 0, // value
		opcodes.OpPush1, 32, // target address
		opcodes.OpPush1, 255,
		opcodes.OpPush1, 255,
		opcodes.OpMul, // requested child gas = 65025
		opcodes.OpCall,
	}

	result, err := RunWithState(callerCode, 100_000, state, caller)
	if err != nil {
		t.Fatalf("RunWithState returned an error: %v", err)
	}
	status := mustPopStackForTest(t, result.Stack)
	if got := status.Uint64(); got != 1 {
		t.Fatalf("CALL status = %d, want success (1)", got)
	}
	stored, err := state.GetStorage(target, storage.Word{31: 1})
	if err != nil {
		t.Fatal(err)
	}
	if stored != (storage.Word{31: 42}) {
		t.Fatalf("child storage = %v, want 42", stored)
	}
}

func TestRunCreatesContract(t *testing.T) {
	state := storage.NewMemoryState()
	creator := storage.Address{19: 1}
	code := []byte{
		opcodes.OpPush1, 0, // init-code size
		opcodes.OpPush1, 0, // init-code offset
		opcodes.OpPush1, 0, // value
		opcodes.OpCreate,
	}

	result, err := RunWithState(code, 100_000, state, creator)
	if err != nil {
		t.Fatalf("RunWithState returned an error: %v", err)
	}

	wantAddress := utils.CreateAddress(creator, 0)
	if got := mustPopStackForTest(t, result.Stack); got.ToBig().Cmp(new(big.Int).SetBytes(wantAddress[:])) != 0 {
		t.Fatalf("CREATE result = %x, want %x", got, wantAddress)
	}

	createdNonce, err := state.GetNonce(wantAddress)
	if err != nil {
		t.Fatal(err)
	}
	if createdNonce != 1 {
		t.Fatalf("created account nonce = %d, want 1", createdNonce)
	}
}

func TestProcessTransactionCommitsSuccessfulExecution(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	to := storage.Address{19: 32}
	if err := state.SetBalance(from, storage.Word{31: 100}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(to, []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
	}); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessTransaction(state, Transaction{
		From: from, To: &to, Nonce: 0, GasLimit: 30_000,
	})
	if err != nil {
		t.Fatalf("ProcessTransaction returned an error: %v", err)
	}
	if result.Reverted {
		t.Fatal("successful transaction was marked reverted")
	}

	nonce, err := state.GetNonce(from)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := state.GetStorage(to, storage.Word{31: 1})
	if err != nil {
		t.Fatal(err)
	}
	if nonce != 1 || stored != (storage.Word{31: 42}) {
		t.Fatalf("nonce/storage = %d/%v, want 1/42", nonce, stored)
	}
}

func TestProcessTransactionRevertPreservesNonceAndUndoesExecution(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	to := storage.Address{19: 32}
	if err := state.SetBalance(from, storage.Word{31: 100}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(to, []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpRevert,
	}); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessTransaction(state, Transaction{
		From: from, To: &to, Nonce: 0, Value: storage.Word{31: 10}, GasLimit: 30_000,
	})
	if err != nil {
		t.Fatalf("ProcessTransaction returned an error: %v", err)
	}
	if !result.Reverted {
		t.Fatal("reverted transaction was not marked reverted")
	}

	nonce, err := state.GetNonce(from)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := state.GetStorage(to, storage.Word{31: 1})
	if err != nil {
		t.Fatal(err)
	}
	fromBalance, err := state.GetBalance(from)
	if err != nil {
		t.Fatal(err)
	}
	toBalance, err := state.GetBalance(to)
	if err != nil {
		t.Fatal(err)
	}
	if nonce != 1 || stored != (storage.Word{}) || fromBalance != (storage.Word{31: 100}) || toBalance != (storage.Word{}) {
		t.Fatalf("after revert nonce=%d storage=%v balances=%v/%v", nonce, stored, fromBalance, toBalance)
	}
}

func TestProcessContractCreationTransaction(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	if err := state.SetBalance(from, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessTransaction(state, Transaction{
		From: from, Nonce: 0, GasLimit: 50_000, Data: nil,
	})
	if err != nil {
		t.Fatalf("ProcessTransaction returned an error: %v", err)
	}

	wantAddress := utils.CreateAddress(from, 0)
	code, err := state.GetCode(wantAddress)
	if err != nil {
		t.Fatal(err)
	}
	createdNonce, err := state.GetNonce(wantAddress)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Created || result.CreatedAddress != wantAddress || createdNonce != 1 || len(code) != 0 {
		t.Fatalf("creation result=%v address=%x nonce=%d code=%x", result.Created, result.CreatedAddress, createdNonce, code)
	}
}

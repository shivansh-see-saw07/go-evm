package core

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestRunCallPassesCalldataToChild(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{19: 1}
	target := storage.Address{19: 32}
	if err := state.SetCode(target, []byte{
		opcodes.OpPush1, 0,
		opcodes.OpCallDataLoad,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
	}); err != nil {
		t.Fatal(err)
	}

	code := []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 0,
		opcodes.OpMstore,
		opcodes.OpPush1, 0, // output size
		opcodes.OpPush1, 0, // output offset
		opcodes.OpPush1, 32, // input size
		opcodes.OpPush1, 0, // input offset
		opcodes.OpPush1, 0, // value
		opcodes.OpPush1, 32, // target address
		opcodes.OpPush1, 255,
		opcodes.OpPush1, 255,
		opcodes.OpMul, // requested child gas = 65025
		opcodes.OpCall,
	}

	result, err := RunWithState(code, 100_000, state, caller)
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

func TestRunWithStateRevertsFrameWrites(t *testing.T) {
	state := storage.NewMemoryState()
	address := storage.Address{19: 1}
	code := []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpRevert,
	}

	result, err := RunWithState(code, 30_000, state, address)
	if err != nil {
		t.Fatalf("RunWithState returned an error: %v", err)
	}
	if !result.Reverted || !result.Failed {
		t.Fatalf("result status reverted=%v failed=%v, want both true", result.Reverted, result.Failed)
	}

	stored, err := state.GetStorage(address, storage.Word{31: 1})
	if err != nil {
		t.Fatal(err)
	}
	if stored != (storage.Word{}) {
		t.Fatalf("storage after frame revert = %v, want zero", stored)
	}
}

func TestProcessTransactionExceptionalFailureKeepsNonce(t *testing.T) {
	state := storage.NewMemoryState()
	from := storage.Address{19: 1}
	to := storage.Address{19: 32}
	if err := state.SetBalance(from, storage.Word{31: 100}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(to, []byte{0xFF}); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessTransaction(state, Transaction{
		From: from, To: &to, Nonce: 0, GasLimit: 10_000,
	})
	if err == nil {
		t.Fatal("ProcessTransaction did not report the invalid opcode")
	}
	if result == nil || !result.Failed {
		t.Fatalf("execution result = %+v, want failed result", result)
	}

	nonce, nonceErr := state.GetNonce(from)
	if nonceErr != nil {
		t.Fatal(nonceErr)
	}
	if nonce != 1 {
		t.Fatalf("sender nonce = %d, want 1 after included failed transaction", nonce)
	}
}

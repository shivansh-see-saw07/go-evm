package core

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestCallReceivesCalldataCallerAndValue(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{19: 1}
	target := storage.Address{19: 32}
	if err := state.SetBalance(caller, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(target, []byte{
		opcodes.OpPush1, 0,
		opcodes.OpCallDataLoad,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
		opcodes.OpCaller,
		opcodes.OpPush1, 2,
		opcodes.OpSstore,
		opcodes.OpCallValue,
		opcodes.OpPush1, 3,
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
		opcodes.OpPush1, 5, // value
		opcodes.OpPush1, 32, // target address
		opcodes.OpPush1, 255,
		opcodes.OpPush1, 255,
		opcodes.OpMul, // requested child gas = 65025
		opcodes.OpCall,
	}

	result, err := RunWithState(code, 150_000, state, caller)
	if err != nil {
		t.Fatalf("RunWithState returned an error: %v", err)
	}
	status := mustPopStackForTest(t, result.Stack)
	if got := status.Uint64(); got != 1 {
		t.Fatalf("CALL status = %d, want 1", got)
	}

	for key, want := range map[byte]storage.Word{
		1: {31: 42},
		2: {31: 1},
		3: {31: 5},
	} {
		got, err := state.GetStorage(target, storage.Word{31: key})
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("storage slot %d = %v, want %v", key, got, want)
		}
	}

	callerBalance, _ := state.GetBalance(caller)
	targetBalance, _ := state.GetBalance(target)
	if callerBalance != (storage.Word{31: 5}) || targetBalance != (storage.Word{31: 5}) {
		t.Fatalf("balances caller=%v target=%v, want 5/5", callerBalance, targetBalance)
	}
}

func TestParentRevertUndoesSuccessfulChildCall(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{19: 1}
	target := storage.Address{19: 32}
	if err := state.SetCode(target, []byte{
		opcodes.OpPush1, 42,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
	}); err != nil {
		t.Fatal(err)
	}

	code := []byte{
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 2,
		opcodes.OpPush1, 255,
		opcodes.OpPush1, 255,
		opcodes.OpMul,
		opcodes.OpCall,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpRevert,
	}

	result, err := RunWithState(code, 100_000, state, caller)
	if err != nil {
		t.Fatalf("RunWithState returned an error: %v", err)
	}
	if !result.Reverted {
		t.Fatal("parent frame did not report REVERT")
	}
	stored, err := state.GetStorage(target, storage.Word{31: 1})
	if err != nil {
		t.Fatal(err)
	}
	if stored != (storage.Word{}) {
		t.Fatalf("child write survived parent revert: %v", stored)
	}
}

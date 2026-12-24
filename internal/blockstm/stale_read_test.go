package blockstm

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type staleReadGateState struct {
	*storage.MemoryState
	writer     storage.Address
	contract   storage.Address
	watchedKey storage.Word
	readerRead chan struct{}
	once       sync.Once
}

func (s *staleReadGateState) GetBalance(address storage.Address) (storage.Word, error) {
	if address == s.writer {
		select {
		case <-s.readerRead:
		case <-time.After(10 * time.Second):
			return storage.Word{}, fmt.Errorf("timed out waiting for reader to observe old storage")
		}
	}
	return s.MemoryState.GetBalance(address)
}

func (s *staleReadGateState) GetStorage(address storage.Address, key storage.Word) (storage.Word, error) {
	if address == s.contract && key == s.watchedKey {
		s.once.Do(func() { close(s.readerRead) })
	}
	return s.MemoryState.GetStorage(address, key)
}

func TestExecuteBlockReexecutesReaderAfterStaleStorageRead(t *testing.T) {
	writer := storage.Address{19: 1}
	reader := storage.Address{19: 2}
	contract := storage.Address{19: 32}
	key := storage.Word{31: 1}
	code := staleReadContractCode(reader[19])
	transactions := []core.Transaction{
		{From: writer, To: &contract, Nonce: 0, GasLimit: 100_000},
		{From: reader, To: &contract, Nonce: 0, GasLimit: 100_000},
	}

	newState := func() *storage.MemoryState {
		state := storage.NewMemoryState()
		for _, sender := range []storage.Address{writer, reader} {
			if err := state.SetBalance(sender, storage.Word{31: 100}); err != nil {
				t.Fatal(err)
			}
		}
		if err := state.SetCode(contract, code); err != nil {
			t.Fatal(err)
		}
		return state
	}

	serialState := newState()
	serialResults := make([]*core.ExecutionResult, len(transactions))
	serialErrors := make([]error, len(transactions))
	for index, tx := range transactions {
		serialResults[index], serialErrors[index] = core.ProcessTransaction(serialState, tx)
		if serialResults[index] == nil {
			t.Fatalf("serial transaction %d returned no result: %v", index, serialErrors[index])
		}
		if index == 0 {
			stored, err := serialState.GetStorage(contract, key)
			if err != nil || stored != (storage.Word{31: 1}) {
				t.Fatalf("writer did not establish slot before serial reader: result=%+v error=%v slot=%x slotError=%v", serialResults[index], serialErrors[index], stored, err)
			}
		}
	}
	if serialErrors[1] != nil || serialResults[1].Failed {
		t.Fatalf("serial reader failed: result=%+v error=%v", serialResults[1], serialErrors[1])
	}

	parallelBase := newState()
	parallelState := &staleReadGateState{
		MemoryState: parallelBase,
		writer:      writer,
		contract:    contract,
		watchedKey:  key,
		readerRead:  make(chan struct{}),
	}
	parallelResult, err := ExecuteBlock(parallelState, transactions, 2)
	if err != nil {
		t.Fatalf("ExecuteBlock: %v", err)
	}
	if parallelResult.Reexecutions[1] == 0 {
		t.Fatalf("reader was not re-executed after reading the old slot: reexecutions=%v", parallelResult.Reexecutions)
	}
	if !reflect.DeepEqual(parallelResult.Transactions, serialResults) {
		t.Fatalf("parallel results differ from serial: parallel=%+v serial=%+v", parallelResult.Transactions, serialResults)
	}
	if errors.Is(parallelResult.TransactionErrors[1], stack.ErrUnderflow) {
		t.Fatalf("reader retained its stale-execution underflow: %v", parallelResult.TransactionErrors[1])
	}
	assertDifferentialStateEqual(t, serialState, parallelState, []storage.Address{writer, reader, contract}, []differentialStorageKey{{address: contract, slot: key}})
}

func staleReadContractCode(readerID byte) []byte {
	code := []byte{
		opcodes.OpCaller,
		opcodes.OpPush1, readerID,
		opcodes.OpEq,
		opcodes.OpPush1, 0, // patched to the reader branch
		opcodes.OpJumpi,
	}

	code = append(code, opcodes.OpPush1, 200) // writer's hash-loop counter
	loopStart := len(code)
	code = append(code, opcodes.OpJumpDest)
	code = append(code,
		opcodes.OpPush1, 32,
		opcodes.OpPush1, 0,
		opcodes.OpKeccak256,
		opcodes.OpPop,
		opcodes.OpPush1, 1,
		opcodes.OpSwap1,
		opcodes.OpSub,
		opcodes.OpDup1,
		opcodes.OpIsZero,
		opcodes.OpPush1, 0, // patched to the loop exit
		opcodes.OpJumpi,
		opcodes.OpPush1, byte(loopStart),
		opcodes.OpJump,
	)
	exit := len(code)
	code = append(code,
		opcodes.OpJumpDest,
		opcodes.OpPop,
		opcodes.OpPush1, 1, // value
		opcodes.OpPush1, 1, // slot
		opcodes.OpSstore,
		opcodes.OpPush1, 0,
		opcodes.OpPush1, 0,
		opcodes.OpReturn,
	)

	readerBranch := len(code)
	code[5] = byte(readerBranch)
	code = append(code,
		opcodes.OpJumpDest,
		opcodes.OpPush1, 1,
		opcodes.OpSload,
		opcodes.OpIsZero,
		opcodes.OpPush1, 0, // patched to the underflow path
		opcodes.OpJumpi,
		opcodes.OpPush1, 0, // patched to the safe path when the slot is nonzero
		opcodes.OpJump,
	)
	underflow := len(code)
	code = append(code, opcodes.OpJumpDest, opcodes.OpPush1, 0, opcodes.OpAdd)
	safePath := len(code)
	code = append(code, opcodes.OpJumpDest)
	code[readerBranch+6] = byte(underflow)
	code[readerBranch+9] = byte(safePath)

	// The loop-exit target is encoded at the PUSH1 immediately before JUMPI.
	for index := loopStart; index < exit; index++ {
		if code[index] == opcodes.OpPush1 && index+1 < exit && code[index+1] == 0 && index+2 < exit && code[index+2] == opcodes.OpJumpi {
			code[index+1] = byte(exit)
			break
		}
	}

	return code
}

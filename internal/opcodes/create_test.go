package opcodes

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
	"github.com/shivansh-see-saw07/go-evm/internal/utils"
)

func TestCreateInstallsRuntimeCodeAtDerivedAddress(t *testing.T) {
	state := storage.NewMemoryState()
	creator := storage.Address{0x10, 0x20}
	if err := state.SetBalance(creator, storage.Word{31: 7}); err != nil {
		t.Fatal(err)
	}
	initCode := []byte{0x60, 0x01, 0x00}
	memoryValue := memory.NewMemory()
	memoryValue.Set(4, uint64(len(initCode)), initCode)
	gas := &testGasMeter{remaining: 20_000}
	stackValue := createStack(5, 4, uint64(len(initCode)))
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memoryValue, State: state, Address: creator, Gas: gas,
		RunFrame: func(request FrameRequest) FrameResult {
			if request.Address != utils.CreateAddress(creator, 0) || request.Caller != creator {
				t.Errorf("unexpected CREATE frame address/caller: %+v", request)
			}
			if !bytes.Equal(request.Code, initCode) || request.CallValue != (storage.Word{31: 5}) {
				t.Errorf("unexpected init code/value: code=%x value=%x", request.Code, request.CallValue)
			}
			return FrameResult{ReturnData: []byte{0x60, 0x2A}, GasRemaining: request.GasLimit - 100}
		},
	}

	if err := Create(ctx); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	created := utils.CreateAddress(creator, 0)
	if got := mustPopForTest(t, stackValue); got.ToBig().Cmp(new(big.Int).SetBytes(created[:])) != 0 {
		t.Fatalf("CREATE result = %x, want %x", got, created)
	}
	code, err := state.GetCode(created)
	if err != nil || !bytes.Equal(code, []byte{0x60, 0x2A}) {
		t.Fatalf("created code = %x, err=%v", code, err)
	}
	nonce, _ := state.GetNonce(created)
	creatorNonce, _ := state.GetNonce(creator)
	creatorBalance, _ := state.GetBalance(creator)
	createdBalance, _ := state.GetBalance(created)
	if nonce != 1 || creatorNonce != 1 || creatorBalance != (storage.Word{31: 2}) || createdBalance != (storage.Word{31: 5}) {
		t.Fatalf("nonce/balances created=%d creator=%d creatorBalance=%d createdBalance=%d", nonce, creatorNonce, new(big.Int).SetBytes(creatorBalance[:]), new(big.Int).SetBytes(createdBalance[:]))
	}
	if gas.Remaining() != 19_500 {
		t.Fatalf("remaining gas = %d, want 19500", gas.Remaining())
	}
}

func TestCreateRevertRollsBackAccountButPreservesCreatorNonce(t *testing.T) {
	state := storage.NewMemoryState()
	creator := storage.Address{0x10, 0x20}
	if err := state.SetBalance(creator, storage.Word{31: 4}); err != nil {
		t.Fatal(err)
	}
	memoryValue := memory.NewMemory()
	memoryValue.Set(0, 2, []byte{0x60, 0x00})
	gas := &testGasMeter{remaining: 8000}
	stackValue := createStack(3, 0, 2)
	created := utils.CreateAddress(creator, 0)
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memoryValue, State: state, Address: creator, Gas: gas,
		RunFrame: func(request FrameRequest) FrameResult {
			if err := state.SetStorage(created, storage.Word{31: 1}, storage.Word{31: 99}); err != nil {
				t.Errorf("SetStorage: %v", err)
			}
			return FrameResult{ReturnData: []byte{0xEE}, Reverted: true, GasRemaining: 500}
		},
	}

	if err := Create(ctx); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	got := mustPopForTest(t, stackValue)
	if value := got.Uint64(); value != 0 {
		t.Fatalf("CREATE result = %d, want 0", value)
	}
	creatorNonce, _ := state.GetNonce(creator)
	createdNonce, _ := state.GetNonce(created)
	createdCode, _ := state.GetCode(created)
	creatorBalance, _ := state.GetBalance(creator)
	createdBalance, _ := state.GetBalance(created)
	stored, _ := state.GetStorage(created, storage.Word{31: 1})
	if creatorNonce != 1 || createdNonce != 0 || len(createdCode) != 0 || creatorBalance != (storage.Word{31: 4}) || createdBalance != (storage.Word{}) || stored != (storage.Word{}) {
		t.Fatalf("reverted CREATE state creatorNonce=%d createdNonce=%d code=%x balances=%v/%v storage=%v", creatorNonce, createdNonce, createdCode, creatorBalance, createdBalance, stored)
	}
	if !bytes.Equal(ctx.ReturnData, []byte{0xEE}) {
		t.Fatalf("CREATE return data = %x", ctx.ReturnData)
	}
}

func createStack(value, offset, size uint64) *stack.Stack {
	s := stack.NewStack()
	s.Push(testWordFromUint64(size))
	s.Push(testWordFromUint64(offset))
	s.Push(testWordFromUint64(value))
	return s
}

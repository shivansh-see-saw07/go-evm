package opcodes

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type testGasMeter struct {
	remaining uint64
}

func (g *testGasMeter) Remaining() uint64 { return g.remaining }
func (g *testGasMeter) Consume(amount uint64) error {
	if amount > g.remaining {
		return errTestOutOfGas
	}
	g.remaining -= amount
	return nil
}
func (g *testGasMeter) Refund(amount uint64) { g.remaining += amount }

var errTestOutOfGas = testGasError("out of gas")

type testGasError string

func (e testGasError) Error() string { return string(e) }

func TestCallSuccessTransfersValueAndCopiesOutput(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{0x01}
	target := storage.Address{0x02}
	if err := state.SetBalance(caller, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(target, []byte{0x60, 0x00}); err != nil {
		t.Fatal(err)
	}
	memoryValue := memory.NewMemory()
	memoryValue.Set(0, 3, []byte{0xAA, 0xBB, 0xCC})
	memoryValue.Set(8, 4, []byte{0x11, 0x11, 0x11, 0x11})
	gas := &testGasMeter{remaining: 10_000}
	stackValue := callStack(1000, target, 3, 0, 3, 8, 4)
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memoryValue, State: state, Address: caller, Gas: gas,
		RunFrame: func(request FrameRequest) FrameResult {
			if request.Address != target || request.Caller != caller || request.CallValue != (storage.Word{31: 3}) {
				t.Errorf("unexpected child frame request: %+v", request)
			}
			if !bytes.Equal(request.InputData, []byte{0xAA, 0xBB, 0xCC}) {
				t.Errorf("child input = %x", request.InputData)
			}
			if request.GasLimit != 3285 || request.Depth != 1 {
				t.Errorf("child gas/depth = %d/%d, want 3285/1", request.GasLimit, request.Depth)
			}
			return FrameResult{ReturnData: []byte{0xDE, 0xAD}, GasRemaining: 400}
		},
	}

	if err := Call(ctx); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	got := mustPopForTest(t, stackValue)
	if value := got.Uint64(); value != 1 {
		t.Fatalf("CALL result = %d, want 1", value)
	}
	if got := memoryValue.Get(8, 4); !bytes.Equal(got, []byte{0xDE, 0xAD, 0x11, 0x11}) {
		t.Fatalf("output memory = %x", got)
	}
	callerBalance, _ := state.GetBalance(caller)
	targetBalance, _ := state.GetBalance(target)
	if callerBalance != (storage.Word{31: 7}) || targetBalance != (storage.Word{31: 3}) {
		t.Fatalf("balances caller=%d target=%d", new(big.Int).SetBytes(callerBalance[:]), new(big.Int).SetBytes(targetBalance[:]))
	}
	if gas.Remaining() != 415 {
		t.Fatalf("remaining gas = %d, want 415", gas.Remaining())
	}
}

func TestCallRevertRollsBackTransferAndState(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{0x01}
	target := storage.Address{0x02}
	key := storage.Word{31: 1}
	if err := state.SetBalance(caller, storage.Word{31: 9}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(target, []byte{OpPush1, 0}); err != nil {
		t.Fatal(err)
	}
	memoryValue := memory.NewMemory()
	gas := &testGasMeter{remaining: 20_000}
	stackValue := callStack(800, target, 2, 0, 0, 0, 2)
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memoryValue, State: state, Address: caller, Gas: gas,
		RunFrame: func(request FrameRequest) FrameResult {
			if err := state.SetStorage(target, key, storage.Word{31: 42}); err != nil {
				t.Errorf("SetStorage: %v", err)
			}
			return FrameResult{ReturnData: []byte{0xFA}, Reverted: true, GasRemaining: 300}
		},
	}

	if err := Call(ctx); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	got := mustPopForTest(t, stackValue)
	if value := got.Uint64(); value != 0 {
		t.Fatalf("CALL result = %d, want 0", value)
	}
	callerBalance, _ := state.GetBalance(caller)
	targetBalance, _ := state.GetBalance(target)
	stored, _ := state.GetStorage(target, key)
	if callerBalance != (storage.Word{31: 9}) || targetBalance != (storage.Word{}) || stored != (storage.Word{}) {
		t.Fatalf("reverted state caller=%v target=%v storage=%v", callerBalance, targetBalance, stored)
	}
	if got := memoryValue.Get(0, 2); !bytes.Equal(got, []byte{0xFA, 0x00}) {
		t.Fatalf("revert output memory = %x", got)
	}
	if !bytes.Equal(ctx.ReturnData, []byte{0xFA}) {
		t.Fatalf("return data = %x", ctx.ReturnData)
	}
}

func callStack(gas uint64, target storage.Address, value, inputOffset, inputSize, outputOffset, outputSize uint64) *stack.Stack {
	s := stack.NewStack()
	for _, arg := range []uint64{outputSize, outputOffset, inputSize, inputOffset, value} {
		s.Push(testWordFromUint64(arg))
	}
	s.Push(testWordFromBytes(target[:]))
	s.Push(testWordFromUint64(gas))
	return s
}

func TestCallExecutesIdentityPrecompile(t *testing.T) {
	state := storage.NewMemoryState()
	target := storage.Address{19: 4}
	memoryValue := memory.NewMemory()
	memoryValue.Set(0, 3, []byte{0x12, 0x34, 0x56})
	gas := &testGasMeter{remaining: 10_000}
	stackValue := callStack(1_000, target, 0, 0, 3, 8, 3)
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memoryValue, State: state, Address: storage.Address{19: 1}, Gas: gas,
	}

	if err := Call(ctx); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	got := mustPopForTest(t, stackValue)
	if value := got.Uint64(); value != 1 {
		t.Fatalf("CALL result = %d, want 1", value)
	}
	if got := memoryValue.Get(8, 3); !bytes.Equal(got, []byte{0x12, 0x34, 0x56}) {
		t.Fatalf("output memory = %x, want 123456", got)
	}
	if gas.Remaining() != 9_982 {
		t.Fatalf("remaining gas = %d, want 9982", gas.Remaining())
	}
}

func TestCallIdentityPrecompileOutOfGasReturnsFailure(t *testing.T) {
	state := storage.NewMemoryState()
	target := storage.Address{19: 4}
	memoryValue := memory.NewMemory()
	memoryValue.Set(0, 1, []byte{0xAB})
	gas := &testGasMeter{remaining: 10_000}
	stackValue := callStack(17, target, 0, 0, 1, 8, 1)
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memoryValue, State: state, Address: storage.Address{19: 1}, Gas: gas,
	}

	if err := Call(ctx); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	got := mustPopForTest(t, stackValue)
	if value := got.Uint64(); value != 0 {
		t.Fatalf("CALL result = %d, want 0", value)
	}
	if gas.Remaining() != 9_983 {
		t.Fatalf("remaining gas = %d, want 9983", gas.Remaining())
	}
}

func TestCallValueTransferToPrecompileDoesNotUseNewAccountSurcharge(t *testing.T) {
	state := storage.NewMemoryState()
	caller := storage.Address{19: 1}
	target := storage.Address{19: 4}
	if err := state.SetBalance(caller, storage.Word{31: 10}); err != nil {
		t.Fatal(err)
	}
	gas := &testGasMeter{remaining: 100_000}
	stackValue := callStack(1_000, target, 1, 0, 0, 0, 0)
	ctx := &ExecutionContext{
		Stack: stackValue, Memory: memory.NewMemory(), State: state, Address: caller, Gas: gas,
	}

	if err := Call(ctx); err != nil {
		t.Fatalf("Call returned error: %v", err)
	}
	got := mustPopForTest(t, stackValue)
	if value := got.Uint64(); value != 1 {
		t.Fatalf("CALL result = %d, want 1", value)
	}
	if gas.Remaining() != 91_000 {
		t.Fatalf("remaining gas = %d, want 91000", gas.Remaining())
	}
	callerBalance, _ := state.GetBalance(caller)
	targetBalance, _ := state.GetBalance(target)
	if callerBalance != (storage.Word{31: 9}) || targetBalance != (storage.Word{31: 1}) {
		t.Fatalf("balances caller=%v target=%v", callerBalance, targetBalance)
	}
}

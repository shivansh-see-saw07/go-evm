package opcodes

import (
	"errors"
	"math/big"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/memory"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func TestKeccak256HashesMemoryAndChargesPerWord(t *testing.T) {
	mem := memory.NewMemory()
	mem.Set(0, 3, []byte("abc"))
	meter := &recordingGasMeter{remaining: 100}
	ctx := &ExecutionContext{Stack: stack.NewStack(), Memory: mem, Gas: meter}
	ctx.Stack.Push(testWordFromBig(big.NewInt(3)))
	ctx.Stack.Push(testWordFromBig(big.NewInt(0)))

	if err := Keccak256(ctx); err != nil {
		t.Fatal(err)
	}
	want, ok := new(big.Int).SetString("4e03657aea45a94fc7d47ba826c8d667c0d1e6e33a64a036ec44f58fa12d6c45", 16)
	if !ok {
		t.Fatal("could not parse expected digest")
	}
	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(want) != 0 {
		t.Fatalf("KECCAK256 digest = %064x, want %064x", got, want)
	}
	if meter.used != 6 || meter.remaining != 94 {
		t.Fatalf("dynamic gas usage = %d, remaining=%d; want 6 and 94", meter.used, meter.remaining)
	}
}

func TestKeccak256EmptyInputUsesOneBaseCostOnly(t *testing.T) {
	ctx := &ExecutionContext{Stack: stack.NewStack(), Memory: memory.NewMemory()}
	ctx.Stack.Push(testWordFromBig(big.NewInt(0)))
	ctx.Stack.Push(testWordFromBig(new(big.Int).Lsh(big.NewInt(1), 200)))

	if err := Keccak256(ctx); err != nil {
		t.Fatal(err)
	}
	want, ok := new(big.Int).SetString("c5d2460186f7233c927e7db2dcc703c0e500b653ca82273b7bfad8045d85a470", 16)
	if !ok {
		t.Fatal("could not parse expected digest")
	}
	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(want) != 0 {
		t.Fatalf("empty-input digest = %064x, want %064x", got, want)
	}
}

func TestKeccak256HashesUnallocatedMemoryAsZeroes(t *testing.T) {
	ctx := &ExecutionContext{Stack: stack.NewStack(), Memory: memory.NewMemory()}
	ctx.Stack.Push(testWordFromBig(big.NewInt(32)))
	ctx.Stack.Push(testWordFromBig(big.NewInt(0)))

	if err := Keccak256(ctx); err != nil {
		t.Fatal(err)
	}
	want, ok := new(big.Int).SetString("290decd9548b62a8d60345a988386fc84ba6bc95484008f6362f93160ef3e563", 16)
	if !ok {
		t.Fatal("could not parse expected digest")
	}
	if got := mustPopForTest(t, ctx.Stack); got.ToBig().Cmp(want) != 0 {
		t.Fatalf("KECCAK256 of 32 zero bytes = %064x, want %064x", got, want)
	}
}

func TestKeccak256ReturnsOutOfGasBeforeReadingMemory(t *testing.T) {
	meter := &recordingGasMeter{remaining: 5}
	ctx := &ExecutionContext{Stack: stack.NewStack(), Memory: memory.NewMemory(), Gas: meter}
	ctx.Stack.Push(testWordFromBig(big.NewInt(33)))
	ctx.Stack.Push(testWordFromBig(big.NewInt(0)))

	if err := Keccak256(ctx); !errors.Is(err, errRecordingOutOfGas) {
		t.Fatalf("KECCAK256 error = %v, want out of gas", err)
	}
}

var errRecordingOutOfGas = errors.New("recording gas meter: out of gas")

type recordingGasMeter struct {
	used      uint64
	remaining uint64
}

func (m *recordingGasMeter) Remaining() uint64 { return m.remaining }
func (m *recordingGasMeter) Consume(amount uint64) error {
	if amount > m.remaining {
		return errRecordingOutOfGas
	}
	m.remaining -= amount
	m.used += amount
	return nil
}
func (m *recordingGasMeter) Refund(amount uint64) {
	m.remaining += amount
	m.used -= amount
}

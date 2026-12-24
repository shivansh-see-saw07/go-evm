package stack

import (
	"errors"
	"testing"

	"github.com/holiman/uint256"
)

func TestPopEmptyReturnsUnderflow(t *testing.T) {
	_, err := NewStack().Pop()
	if !errors.Is(err, ErrUnderflow) {
		t.Fatalf("Pop error = %v, want ErrUnderflow", err)
	}
}

func TestPushAndPop(t *testing.T) {
	s := NewStack()
	want := uint256.NewInt(42)
	if err := s.Push(*want); err != nil {
		t.Fatal(err)
	}

	got, err := s.Pop()
	if err != nil {
		t.Fatal(err)
	}
	if !got.Eq(want) {
		t.Fatalf("Pop returned %s, want %s", &got, want)
	}
}

func TestPopReturnsValuesInLIFOOrder(t *testing.T) {
	s := NewStack()
	if err := s.Push(*uint256.NewInt(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Push(*uint256.NewInt(2)); err != nil {
		t.Fatal(err)
	}

	if got, err := s.Pop(); err != nil || !got.Eq(uint256.NewInt(2)) {
		t.Fatalf("first pop = %v, %v; want 2, nil", &got, err)
	}
	if got, err := s.Pop(); err != nil || !got.Eq(uint256.NewInt(1)) {
		t.Fatalf("second pop = %v, %v; want 1, nil", &got, err)
	}
}

func TestPushOverflowReturnsErrorWithoutChangingStack(t *testing.T) {
	s := NewStack()
	for i := 0; i < MaxDepth; i++ {
		if err := s.Push(uint256.Int{uint64(i)}); err != nil {
			t.Fatalf("Push %d: %v", i, err)
		}
	}
	if err := s.Push(uint256.Int{}); !errors.Is(err, ErrOverflow) {
		t.Fatalf("overflow Push error = %v, want ErrOverflow", err)
	}
	for i := MaxDepth - 1; i >= 0; i-- {
		got, err := s.Pop()
		if err != nil || got.Uint64() != uint64(i) {
			t.Fatalf("Pop after failed push = %v, %v; want %d, nil", &got, err, i)
		}
	}
}

func TestSwapTopExchangesTheTopTwoValues(t *testing.T) {
	s := NewStack()
	if err := s.Push(*uint256.NewInt(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.Push(*uint256.NewInt(2)); err != nil {
		t.Fatal(err)
	}

	if err := s.SwapTop(); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Pop(); err != nil || !got.Eq(uint256.NewInt(1)) {
		t.Fatalf("top after swap = %v, %v; want 1, nil", &got, err)
	}
	if got, err := s.Pop(); err != nil || !got.Eq(uint256.NewInt(2)) {
		t.Fatalf("next after swap = %v, %v; want 2, nil", &got, err)
	}
}

func TestSwapTopUnderflowReturnsErrorWithoutChangingStack(t *testing.T) {
	for _, values := range [][]uint64{nil, {1}} {
		s := NewStack()
		for _, value := range values {
			if err := s.Push(*uint256.NewInt(value)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SwapTop(); !errors.Is(err, ErrUnderflow) {
			t.Fatalf("SwapTop with %d values returned %v, want ErrUnderflow", len(values), err)
		}
		if len(values) == 1 {
			if got, err := s.Peek(); err != nil || got.Uint64() != 1 {
				t.Fatalf("stack changed after failed swap: got %v, %v", &got, err)
			}
		}
	}
}

func TestPeekDoesNotRemoveValue(t *testing.T) {
	s := NewStack()
	if err := s.Push(*uint256.NewInt(7)); err != nil {
		t.Fatal(err)
	}

	if got, err := s.Peek(); err != nil || !got.Eq(uint256.NewInt(7)) {
		t.Fatalf("Peek = %v, %v; want 7, nil", &got, err)
	}
	if got, err := s.Pop(); err != nil || !got.Eq(uint256.NewInt(7)) {
		t.Fatalf("Pop after peek = %v, %v; want 7, nil", &got, err)
	}
}

func TestPeekEmptyReturnsUnderflow(t *testing.T) {
	_, err := NewStack().Peek()
	if !errors.Is(err, ErrUnderflow) {
		t.Fatalf("Peek error = %v, want ErrUnderflow", err)
	}
}

func TestStackValuesAreCopied(t *testing.T) {
	value := *uint256.NewInt(42)
	s := NewStack()
	if err := s.Push(value); err != nil {
		t.Fatal(err)
	}
	if err := s.Push(value); err != nil {
		t.Fatal(err)
	}

	popped, err := s.Pop()
	if err != nil {
		t.Fatal(err)
	}
	popped.SetUint64(0)
	peeked, err := s.Peek()
	if err != nil {
		t.Fatal(err)
	}
	peeked.SetUint64(1)

	if got, err := s.Pop(); err != nil || !got.Eq(uint256.NewInt(42)) {
		t.Fatalf("remaining stack value changed through a copy: got %v, %v", &got, err)
	}
}

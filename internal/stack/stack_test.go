package stack

import (
	"testing"

	"github.com/holiman/uint256"
)

func TestPopEmptyPanics(t *testing.T) {
	s := NewStack()
	defer func() {
		if recover() == nil {
			t.Fatal("Pop did not panic on an empty stack")
		}
	}()
	s.Pop()
}

func TestPushAndPop(t *testing.T) {
	s := NewStack()
	want := uint256.NewInt(42)

	s.Push(*want)
	got := s.Pop()

	if !got.Eq(want) {
		t.Fatalf("Pop returned %s, want %s", &got, want)
	}
}

func TestPopReturnsValuesInLIFOOrder(t *testing.T) {
	s := NewStack()
	s.Push(*uint256.NewInt(1))
	s.Push(*uint256.NewInt(2))

	if got := s.Pop(); !got.Eq(uint256.NewInt(2)) {
		t.Fatalf("first pop returned %s, want 2", &got)
	}
	if got := s.Pop(); !got.Eq(uint256.NewInt(1)) {
		t.Fatalf("second pop returned %s, want 1", &got)
	}
}

func TestSwapTopExchangesTheTopTwoValues(t *testing.T) {
	s := NewStack()
	s.Push(*uint256.NewInt(1))
	s.Push(*uint256.NewInt(2))

	s.SwapTop()

	if got := s.Pop(); !got.Eq(uint256.NewInt(1)) {
		t.Fatalf("top after swap = %s, want 1", &got)
	}
	if got := s.Pop(); !got.Eq(uint256.NewInt(2)) {
		t.Fatalf("next after swap = %s, want 2", &got)
	}
}

func TestPeekDoesNotRemoveValue(t *testing.T) {
	s := NewStack()
	s.Push(*uint256.NewInt(7))

	if got := s.Peek(); !got.Eq(uint256.NewInt(7)) {
		t.Fatalf("Peek returned %s, want 7", &got)
	}
	if got := s.Pop(); !got.Eq(uint256.NewInt(7)) {
		t.Fatalf("Pop after peek returned %s, want 7", &got)
	}
}

func TestStackValuesAreCopied(t *testing.T) {
	value := *uint256.NewInt(42)
	s := NewStack()
	s.Push(value)
	s.Push(value)

	popped := s.Pop()
	popped.SetUint64(0)
	peeked := s.Peek()
	peeked.SetUint64(1)

	if got := s.Pop(); !got.Eq(uint256.NewInt(42)) {
		t.Fatalf("remaining stack value changed through a copy: got %s, want 42", &got)
	}
}

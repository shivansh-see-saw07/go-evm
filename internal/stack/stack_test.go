package stack

import (
	"math/big"
	"testing"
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
	want := big.NewInt(42)

	s.Push(want)
	got := s.Pop()

	if got.Cmp(want) != 0 {
		t.Fatalf("Pop returned %s, want %s", got, want)

	}
}
func TestPopReturnsValuesinLIFOOrder(t *testing.T) {
	s := NewStack()

	s.Push(big.NewInt(1))
	s.Push(big.NewInt(2))

	if got := s.Pop(); got.Cmp(big.NewInt(2)) != 0 {
		t.Fatalf("first pop returned %s , needed 2", got)

	}
	if got := s.Pop(); got.Cmp(big.NewInt(1)) != 0 {
		t.Fatalf("first pop returned %s , needed 1", got)

	}
}
func TestPeekDoesNotRemoveValue(t *testing.T) {
	s := NewStack()
	s.Push(big.NewInt(7))

	if got := s.Peek(); got.Cmp(big.NewInt(7)) != 0 {
		t.Fatalf("Peek returned %s , want 7", got)

	}
	if got := s.Pop(); got.Cmp(big.NewInt(7)) != 0 {
		t.Fatalf("Pop after peek returned %s, want 7", got)
	}
}

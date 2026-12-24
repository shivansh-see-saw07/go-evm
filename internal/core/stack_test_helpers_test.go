package core

import (
	"testing"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

func mustPopStackForTest(t *testing.T, s *stack.Stack) uint256.Int {
	t.Helper()
	value, err := s.Pop()
	if err != nil {
		t.Fatal(err)
	}
	return value
}

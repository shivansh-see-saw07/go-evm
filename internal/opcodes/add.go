package opcodes

import (
	"math/big"

	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

var wordModulus = new(big.Int).Lsh(big.NewInt(1), 256)

func Add(s *stack.Stack) {
	right := s.Pop()
	left := s.Pop()

	result := new(big.Int).Add(left, right)
	result.Mod(result, wordModulus)

	s.Push(result)
}

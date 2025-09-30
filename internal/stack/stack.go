package stack

import "math/big"

type Stack struct {
	data []*big.Int
}

func NewStack() *Stack {
	return &Stack{data: make([]*big.Int, 0, 1024)}
} //initialize an empty stack
func (s *Stack) Push(value *big.Int) {
	if len(s.data) >= 1024 {
		panic("stack overflow")
	}
	s.data = append(s.data, new(big.Int).Set(value))
}
func (s *Stack) Pop() *big.Int {
	if len(s.data) == 0 {
		panic("stack underflow")
	}
	value := s.data[len(s.data)-1]
	s.data = s.data[:len(s.data)-1]
	return value
}
func (s *Stack) Peek() *big.Int {
	if len(s.data) == 0 {
		panic("Stack Empty!")
	}
	return s.data[len(s.data)-1]
}

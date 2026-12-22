package stack

import "github.com/holiman/uint256"

type Stack struct {
	data []uint256.Int
}

func NewStack() *Stack {
	return &Stack{}
} //initialize an empty stack
func (s *Stack) Push(value uint256.Int) {
	if len(s.data) >= 1024 {
		panic("stack overflow")
	}
	s.data = append(s.data, value)
}
func (s *Stack) Pop() uint256.Int {
	if len(s.data) == 0 {
		panic("stack underflow")
	}
	value := s.data[len(s.data)-1]
	s.data = s.data[:len(s.data)-1]
	return value
}
func (s *Stack) Peek() uint256.Int {
	if len(s.data) == 0 {
		panic("Stack Empty!")
	}
	return s.data[len(s.data)-1]
}

func (s *Stack) SwapTop() {
	if len(s.data) < 2 {
		panic("stack underflow")
	}
	top := len(s.data) - 1
	s.data[top], s.data[top-1] = s.data[top-1], s.data[top]
}

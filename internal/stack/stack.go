package stack

import (
	"errors"

	"github.com/holiman/uint256"
)

const MaxDepth = 1024

var (
	ErrUnderflow = errors.New("stack underflow")
	ErrOverflow  = errors.New("stack overflow")
)

type Stack struct {
	data []uint256.Int
}

func NewStack() *Stack {
	return &Stack{}
}

func (s *Stack) Len() int {
	return len(s.data)
}

func (s *Stack) Push(value uint256.Int) error {
	if len(s.data) >= MaxDepth {
		return ErrOverflow
	}
	s.data = append(s.data, value)
	return nil
}

func (s *Stack) Pop() (uint256.Int, error) {
	if len(s.data) == 0 {
		return uint256.Int{}, ErrUnderflow
	}
	last := len(s.data) - 1
	value := s.data[last]
	s.data = s.data[:last]
	return value, nil
}

func (s *Stack) Peek() (uint256.Int, error) {
	if len(s.data) == 0 {
		return uint256.Int{}, ErrUnderflow
	}
	return s.data[len(s.data)-1], nil
}

func (s *Stack) SwapTop() error {
	if len(s.data) < 2 {
		return ErrUnderflow
	}
	top := len(s.data) - 1
	s.data[top], s.data[top-1] = s.data[top-1], s.data[top]
	return nil
}

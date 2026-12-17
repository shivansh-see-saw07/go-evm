package memory

import (
	"bytes"
	"testing"
)

func TestSetAndGet(t *testing.T) {
	m := NewMemory()
	want := []byte{0xAA, 0xBB}

	m.Set(2, uint64(len(want)), want)
	got := m.Get(2, uint64(len(want)))

	if !bytes.Equal(got, want) {
		t.Fatalf("Get() = %v, want %v", got, want)

	}
}
func TestGetPadsPastEndWithZeroes(t *testing.T) {
	m := NewMemory()
	m.Set(0, 2, []byte{0xAA, 0xBB})

	got := m.Get(1, 3)
	want := []byte{0xBB, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("Get() = %v, want %v", got, want)

	}
}
func TestGetStartingPastEndReturnsZeroes(t *testing.T) {
	m := NewMemory()

	got := m.Get(5, 3)
	want := []byte{0, 0, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("Get()= %v , want %v", got, want)
	}
}
func TestSetDoesNotWritePastSize(t *testing.T) {
	m := NewMemory()
	m.Set(0, 4, []byte{0x10, 0x20, 0x30, 0x40})
	m.Set(1, 1, []byte{0xAA, 0xBB})

	got := m.Get(0, 4)
	want := []byte{0x10, 0xAA, 0x30, 0x40}

	if !bytes.Equal(got, want) {
		t.Fatalf("Get() after Set() = %v, want %v", got, want)
	}
}

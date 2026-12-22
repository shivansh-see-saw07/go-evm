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
func TestViewReturnsMemoryWithoutCopyAndZeroPaddingLength(t *testing.T) {
	m := NewMemory()
	m.Set(2, 3, []byte{0xAA, 0xBB, 0xCC})

	view, zeroPadding := m.View(3, 4)
	if !bytes.Equal(view, []byte{0xBB, 0xCC}) {
		t.Fatalf("View() bytes = %v, want [187 204]", view)
	}
	if zeroPadding != 2 {
		t.Fatalf("View() zero padding = %d, want 2", zeroPadding)
	}

	view[0] = 0x11
	if got := m.Get(3, 1); got[0] != 0x11 {
		t.Fatalf("View() did not alias memory: Get() = %v", got)
	}
}

func TestViewPastEndReturnsOnlyZeroPadding(t *testing.T) {
	m := NewMemory()
	view, zeroPadding := m.View(5, 3)
	if len(view) != 0 || zeroPadding != 3 {
		t.Fatalf("View() = (%v, %d), want (empty, 3)", view, zeroPadding)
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

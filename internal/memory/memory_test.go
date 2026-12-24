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

func TestExpansionCostUsesIncrementalEVMFormula(t *testing.T) {
	tests := []struct {
		name   string
		offset uint64
		size   uint64
		want   uint64
	}{
		{name: "empty ignores offset", offset: 1 << 60, size: 0, want: 0},
		{name: "one byte", size: 1, want: 3},
		{name: "one word", size: 32, want: 3},
		{name: "two words", size: 33, want: 6},
		{name: "word boundary at offset", offset: 31, size: 1, want: 3},
		{name: "crosses word boundary", offset: 31, size: 2, want: 6},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := NewMemory().ExpansionCost(test.offset, test.size)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("ExpansionCost(%d, %d) = %d, want %d", test.offset, test.size, got, test.want)
			}
		})
	}
}

func TestExpansionCostChargesOnlyGrowth(t *testing.T) {
	m := NewMemory()
	if err := m.Expand(0, 32); err != nil {
		t.Fatal(err)
	}
	if got, err := m.ExpansionCost(1, 31); err != nil || got != 0 {
		t.Fatalf("cost within existing word = %d, err=%v; want 0, nil", got, err)
	}
	if got, err := m.ExpansionCost(0, 33); err != nil || got != 3 {
		t.Fatalf("cost to grow by one word = %d, err=%v; want 3, nil", got, err)
	}
}

func TestExpandRoundsToWordsAndPreservesData(t *testing.T) {
	m := NewMemory()
	m.Set(0, 2, []byte{0xAA, 0xBB})
	if err := m.Expand(31, 2); err != nil {
		t.Fatal(err)
	}
	if got := len(m.store); got != 64 {
		t.Fatalf("expanded memory size = %d, want 64", got)
	}
	if got := m.Get(0, 2); !bytes.Equal(got, []byte{0xAA, 0xBB}) {
		t.Fatalf("existing bytes changed on expansion: %x", got)
	}
}

func TestExpansionCostRejectsOverflowingRangesAndCosts(t *testing.T) {
	m := NewMemory()
	if _, err := m.ExpansionCost(^uint64(0), 2); err == nil {
		t.Fatal("ExpansionCost accepted an overflowing range")
	}
	if _, err := m.ExpansionCost(0, maxInt()); err == nil {
		t.Fatal("ExpansionCost accepted a size that cannot be word-rounded as int")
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

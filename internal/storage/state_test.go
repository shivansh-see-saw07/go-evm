package storage

import "testing"

func TestMemoryStateReturnsZeroForMissingSlot(t *testing.T) {
	state := NewMemoryState()

	got, err := state.GetStorage(Address{}, Word{})
	if err != nil {
		t.Fatalf("GetStorage returned an error: %v", err)
	}
	if got != (Word{}) {
		t.Fatalf("GetStorage() = %v, want a zero word", got)
	}
}

func TestMemoryStateStoresValuesPerAddressAndSlot(t *testing.T) {
	state := NewMemoryState()

	addressA := Address{0xAA}
	addressB := Address{0xBB}
	key := Word{0x01}
	valueA := Word{0x11}
	valueB := Word{0x22}

	if err := state.SetStorage(addressA, key, valueA); err != nil {
		t.Fatalf("SetStorage for address A returned an error: %v", err)
	}
	if err := state.SetStorage(addressB, key, valueB); err != nil {
		t.Fatalf("SetStorage for address B returned an error: %v", err)
	}

	gotA, err := state.GetStorage(addressA, key)
	if err != nil {
		t.Fatalf("GetStorage for address A returned an error: %v", err)
	}
	gotB, err := state.GetStorage(addressB, key)
	if err != nil {
		t.Fatalf("GetStorage for address B returned an error: %v", err)
	}

	if gotA != valueA {
		t.Fatalf("storage for address A = %v, want %v", gotA, valueA)
	}
	if gotB != valueB {
		t.Fatalf("storage for address B = %v, want %v", gotB, valueB)
	}
}

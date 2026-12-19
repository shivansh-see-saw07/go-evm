package storage

import (
	"bytes"
	"testing"
)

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

func TestMemoryStateReturnsZeroForMissingAccountData(t *testing.T) {
	state := NewMemoryState()
	address := Address{0xAA}

	code, err := state.GetCode(address)
	if err != nil {
		t.Fatalf("GetCode returned an error: %v", err)
	}
	if len(code) != 0 {
		t.Fatalf("GetCode() = %v, want empty code", code)
	}

	balance, err := state.GetBalance(address)
	if err != nil {
		t.Fatalf("GetBalance returned an error: %v", err)
	}
	if balance != (Word{}) {
		t.Fatalf("GetBalance() = %v, want zero balance", balance)
	}

	nonce, err := state.GetNonce(address)
	if err != nil {
		t.Fatalf("GetNonce returned an error: %v", err)
	}
	if nonce != 0 {
		t.Fatalf("GetNonce() = %d, want 0", nonce)
	}
}

func TestMemoryStateCopiesAccountCode(t *testing.T) {
	state := NewMemoryState()
	address := Address{0xAA}
	code := []byte{0x60, 0x2A}

	if err := state.SetCode(address, code); err != nil {
		t.Fatalf("SetCode returned an error: %v", err)
	}
	code[0] = 0xFF

	got, err := state.GetCode(address)
	if err != nil {
		t.Fatalf("GetCode returned an error: %v", err)
	}
	want := []byte{0x60, 0x2A}
	if !bytes.Equal(got, want) {
		t.Fatalf("GetCode() = %v, want %v", got, want)
	}

	got[1] = 0x00
	gotAgain, err := state.GetCode(address)
	if err != nil {
		t.Fatalf("second GetCode returned an error: %v", err)
	}
	if !bytes.Equal(gotAgain, want) {
		t.Fatalf("stored code changed through returned slice: got %v, want %v", gotAgain, want)
	}
}

func TestMemoryStateStoresBalanceAndNoncePerAddress(t *testing.T) {
	state := NewMemoryState()
	addressA := Address{0xAA}
	addressB := Address{0xBB}
	balanceA := Word{31: 100}
	balanceB := Word{31: 200}

	if err := state.SetBalance(addressA, balanceA); err != nil {
		t.Fatalf("SetBalance for address A returned an error: %v", err)
	}
	if err := state.SetBalance(addressB, balanceB); err != nil {
		t.Fatalf("SetBalance for address B returned an error: %v", err)
	}
	if err := state.SetNonce(addressA, 7); err != nil {
		t.Fatalf("SetNonce for address A returned an error: %v", err)
	}
	if err := state.SetNonce(addressB, 11); err != nil {
		t.Fatalf("SetNonce for address B returned an error: %v", err)
	}

	gotBalanceA, err := state.GetBalance(addressA)
	if err != nil {
		t.Fatalf("GetBalance for address A returned an error: %v", err)
	}
	gotBalanceB, err := state.GetBalance(addressB)
	if err != nil {
		t.Fatalf("GetBalance for address B returned an error: %v", err)
	}
	if gotBalanceA != balanceA || gotBalanceB != balanceB {
		t.Fatalf("balances = (%v, %v), want (%v, %v)", gotBalanceA, gotBalanceB, balanceA, balanceB)
	}

	gotNonceA, err := state.GetNonce(addressA)
	if err != nil {
		t.Fatalf("GetNonce for address A returned an error: %v", err)
	}
	gotNonceB, err := state.GetNonce(addressB)
	if err != nil {
		t.Fatalf("GetNonce for address B returned an error: %v", err)
	}
	if gotNonceA != 7 || gotNonceB != 11 {
		t.Fatalf("nonces = (%d, %d), want (7, 11)", gotNonceA, gotNonceB)
	}
}

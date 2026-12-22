package utils

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestCreateAddressZeroAddressNonceZero(t *testing.T) {
	got := CreateAddress(storage.Address{}, 0)
	want := storage.Address{
		0xbd, 0x77, 0x04, 0x16, 0xa3, 0x34, 0x5f, 0x91, 0xe4, 0xb3,
		0x45, 0x76, 0xcb, 0x80, 0x4a, 0x57, 0x6f, 0xa4, 0x8e, 0xb1,
	}
	if got != want {
		t.Fatalf("CreateAddress(zero, 0) = %x, want %x", got, want)
	}
}

func TestCreateAddressNonceChangesAddress(t *testing.T) {
	creator := storage.Address{0x12, 0x34, 0x56}
	if gotZero, gotOne := CreateAddress(creator, 0), CreateAddress(creator, 1); gotZero == gotOne {
		t.Fatalf("CreateAddress(creator, 0) == CreateAddress(creator, 1) == %x", gotZero)
	}
}

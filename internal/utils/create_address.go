package utils

import (
	"golang.org/x/crypto/sha3"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

// CreateAddress derives the Ethereum contract address for a CREATE operation.
func CreateAddress(creator storage.Address, nonce uint64) storage.Address {
	var nonceBytes [8]byte
	var nonceLen int
	for value := nonce; value > 0; value >>= 8 {
		nonceBytes[7-nonceLen] = byte(value)
		nonceLen++
	}

	// RLP-encode the nonce as an integer (zero is the empty byte string).
	nonceRLP := make([]byte, 0, 9)
	switch {
	case nonceLen == 0:
		nonceRLP = append(nonceRLP, 0x80)
	case nonceLen == 1 && nonceBytes[7] < 0x80:
		nonceRLP = append(nonceRLP, nonceBytes[7])
	default:
		nonceRLP = append(nonceRLP, 0x80+byte(nonceLen))
		nonceRLP = append(nonceRLP, nonceBytes[8-nonceLen:]...)
	}

	// The creator address is a 20-byte RLP string, and the list payload
	// length is always below the short-list threshold of 56 bytes.
	payloadLen := 1 + len(creator) + len(nonceRLP)
	encoded := make([]byte, 0, payloadLen+1)
	encoded = append(encoded, 0xc0+byte(payloadLen), 0x80+byte(len(creator)))
	encoded = append(encoded, creator[:]...)
	encoded = append(encoded, nonceRLP...)

	hash := sha3.NewLegacyKeccak256()
	_, _ = hash.Write(encoded)
	digest := hash.Sum(nil)

	var address storage.Address
	copy(address[:], digest[len(digest)-len(address):])
	return address
}

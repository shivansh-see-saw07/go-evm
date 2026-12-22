package opcodes

import (
	"math/big"

	"github.com/holiman/uint256"
)

func testWordFromBig(value *big.Int) uint256.Int {
	var word uint256.Int
	if overflow := word.SetFromBig(value); overflow {
		panic("test value does not fit uint256")
	}
	return word
}

func testWordFromBytes(value []byte) uint256.Int {
	var word uint256.Int
	word.SetBytes(value)
	return word
}

func testWordFromUint64(value uint64) uint256.Int {
	var word uint256.Int
	word.SetUint64(value)
	return word
}

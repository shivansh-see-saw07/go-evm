package precompile

import (
	"crypto/sha256"
	"errors"
	"math/big"

	"github.com/consensys/gnark-crypto/ecc/bn254"
	secpECDSA "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"golang.org/x/crypto/ripemd160"
	"golang.org/x/crypto/sha3"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

var (
	ErrOutOfGas     = errors.New("precompile out of gas")
	ErrInvalidInput = errors.New("invalid precompile input")
)

func IsPrecompile(address storage.Address) bool {
	return address == (storage.Address{19: 1}) ||
		address == (storage.Address{19: 2}) ||
		address == (storage.Address{19: 3}) ||
		address == (storage.Address{19: 4}) ||
		address == (storage.Address{19: 5}) ||
		address == (storage.Address{19: 6}) ||
		address == (storage.Address{19: 7}) ||
		address == (storage.Address{19: 8}) ||
		address == (storage.Address{19: 9})
}

func Execute(
	address storage.Address,
	input []byte,
	gasLimit uint64,
) (output []byte, gasUsed uint64, handled bool, err error) {
	if !IsPrecompile(address) {
		return nil, 0, false, nil
	}

	words := uint64(len(input)) / 32
	if len(input)%32 != 0 {
		words++
	}

	var cost uint64
	switch address[19] {
	case 1:
		cost = 3_000
	case 2:
		cost = 60 + words*12
	case 3:
		cost = 600 + words*120
	case 4:
		cost = 15 + words*3
	case 5:
		cost = modExpGasCost(input)
	case 6:
		cost = 150
	case 7:
		cost = 6_000
	case 8:
		cost = pairingGasCost(len(input))
	case 9:
		cost = blake2FGasCost(input)
	}
	if gasLimit < cost {
		return nil, gasLimit, true, ErrOutOfGas
	}

	switch address[19] {
	case 1:
		output = executeECRecover(input)
	case 2:
		digest := sha256.Sum256(input)
		output = append([]byte(nil), digest[:]...)
	case 3:
		hash := ripemd160.New()
		_, _ = hash.Write(input)
		digest := hash.Sum(nil)
		output = make([]byte, 32)
		copy(output[12:], digest)
	case 4:
		output = append([]byte(nil), input...)
	case 5:
		output, err = executeModExp(input)
	case 6:
		output, err = executeBNAdd(input)
	case 7:
		output, err = executeBNScalarMul(input)
	case 8:
		output, err = executeBNPairing(input)
	case 9:
		output, err = executeBlake2F(input)
	}
	if err != nil {
		return nil, gasLimit, true, ErrInvalidInput
	}
	return output, cost, true, nil
}

func executeBNAdd(input []byte) ([]byte, error) {
	padded := make([]byte, 128)
	copy(padded, input)

	var left, right bn254.G1Affine
	if _, err := left.SetBytes(padded[:64]); err != nil {
		return nil, err
	}
	if _, err := right.SetBytes(padded[64:]); err != nil {
		return nil, err
	}

	var result bn254.G1Affine
	result.Add(&left, &right)
	encoded := result.RawBytes()
	return append([]byte(nil), encoded[:]...), nil
}

func executeBNScalarMul(input []byte) ([]byte, error) {
	padded := make([]byte, 96)
	copy(padded, input)

	var point bn254.G1Affine
	if _, err := point.SetBytes(padded[:64]); err != nil {
		return nil, err
	}
	scalar := new(big.Int).SetBytes(padded[64:])
	var result bn254.G1Affine
	result.ScalarMultiplication(&point, scalar)
	encoded := result.RawBytes()
	return append([]byte(nil), encoded[:]...), nil
}

func executeBNPairing(input []byte) ([]byte, error) {
	if len(input)%192 != 0 {
		return nil, ErrInvalidInput
	}

	if len(input) == 0 {
		output := make([]byte, 32)
		output[31] = 1
		return output, nil
	}

	pairCount := len(input) / 192
	g1Points := make([]bn254.G1Affine, pairCount)
	g2Points := make([]bn254.G2Affine, pairCount)
	for i := 0; i < pairCount; i++ {
		pair := input[i*192 : (i+1)*192]
		if _, err := g1Points[i].SetBytes(pair[:64]); err != nil {
			return nil, err
		}
		if _, err := g2Points[i].SetBytes(pair[64:]); err != nil {
			return nil, err
		}
	}

	valid, err := bn254.PairingCheck(g1Points, g2Points)
	if err != nil {
		return nil, err
	}
	output := make([]byte, 32)
	if valid {
		output[31] = 1
	}
	return output, nil
}

func pairingGasCost(inputLength int) uint64 {
	const baseCost uint64 = 45_000
	const perPairCost uint64 = 34_000
	pairs := uint64(inputLength / 192)
	if pairs > (^uint64(0)-baseCost)/perPairCost {
		return ^uint64(0)
	}
	return baseCost + pairs*perPairCost
}

func executeECRecover(input []byte) []byte {
	var padded [128]byte
	if len(input) > len(padded) {
		input = input[:len(padded)]
	}
	copy(padded[:], input)

	if !allZero(padded[32:63]) || (padded[63] != 27 && padded[63] != 28) {
		return nil
	}

	signature := make([]byte, 65)
	signature[0] = padded[63]
	copy(signature[1:], padded[64:])
	publicKey, _, err := secpECDSA.RecoverCompact(signature, padded[:32])
	if err != nil {
		return nil
	}

	publicKeyBytes := publicKey.SerializeUncompressed()
	hash := sha3.NewLegacyKeccak256()
	_, _ = hash.Write(publicKeyBytes[1:])
	digest := hash.Sum(nil)
	output := make([]byte, 32)
	copy(output[12:], digest[12:])
	return output
}

func allZero(value []byte) bool {
	for _, b := range value {
		if b != 0 {
			return false
		}
	}
	return true
}

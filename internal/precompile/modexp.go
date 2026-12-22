package precompile

import "math/big"

const maxModExpOperandBytes uint64 = 1 << 20

var (
	modExpDivisor    = big.NewInt(20)
	modExpLength32   = big.NewInt(32)
	modExpLength64   = big.NewInt(64)
	modExpLength1024 = big.NewInt(1024)
)

func modExpGasCost(input []byte) uint64 {
	baseLength := readLengthWord(input, 0)
	exponentLength := readLengthWord(input, 32)
	modulusLength := readLengthWord(input, 64)

	maximumLength := new(big.Int).Set(baseLength)
	if modulusLength.Cmp(maximumLength) > 0 {
		maximumLength.Set(modulusLength)
	}
	complexity := modExpComplexity(maximumLength)

	exponentHead := readExponentHead(input, baseLength, exponentLength)
	iterationCount := big.NewInt(0)
	if exponentHead.Sign() > 0 {
		iterationCount.SetInt64(int64(exponentHead.BitLen() - 1))
	}
	if exponentLength.Cmp(modExpLength32) > 0 {
		extraBytes := new(big.Int).Sub(exponentLength, modExpLength32)
		extraBytes.Mul(extraBytes, big.NewInt(8))
		iterationCount.Add(iterationCount, extraBytes)
	}
	if iterationCount.Sign() < 1 {
		iterationCount.SetInt64(1)
	}

	gasCost := new(big.Int).Mul(complexity, iterationCount)
	gasCost.Div(gasCost, modExpDivisor)
	if !gasCost.IsUint64() {
		return ^uint64(0)
	}
	return gasCost.Uint64()
}

func modExpComplexity(length *big.Int) *big.Int {
	lengthSquared := new(big.Int).Mul(length, length)
	switch {
	case length.Cmp(modExpLength64) <= 0:
		return lengthSquared
	case length.Cmp(modExpLength1024) <= 0:
		result := new(big.Int).Div(lengthSquared, big.NewInt(4))
		result.Add(result, new(big.Int).Mul(big.NewInt(96), length))
		return result.Sub(result, big.NewInt(3_072))
	default:
		result := new(big.Int).Div(lengthSquared, big.NewInt(16))
		result.Add(result, new(big.Int).Mul(big.NewInt(480), length))
		return result.Sub(result, big.NewInt(199_680))
	}
}

func readLengthWord(input []byte, offset int) *big.Int {
	var word [32]byte
	if offset < len(input) {
		copy(word[:], input[offset:min(offset+len(word), len(input))])
	}
	return new(big.Int).SetBytes(word[:])
}

func readExponentHead(input []byte, baseLength, exponentLength *big.Int) *big.Int {
	if exponentLength.Sign() == 0 || !baseLength.IsUint64() {
		return new(big.Int)
	}

	start := baseLength.Uint64()
	if start > ^uint64(0)-96 {
		return new(big.Int)
	}
	start += 96
	if start >= uint64(len(input)) {
		return new(big.Int)
	}

	bytesToRead := uint64(32)
	if exponentLength.Cmp(modExpLength32) < 0 {
		bytesToRead = exponentLength.Uint64()
	}
	available := uint64(len(input)) - start
	if bytesToRead > available {
		bytesToRead = available
	}
	var head [32]byte
	copy(head[:], input[int(start):int(start+bytesToRead)])
	return new(big.Int).SetBytes(head[:])
}

func executeModExp(input []byte) ([]byte, error) {
	baseLength := readLengthWord(input, 0)
	exponentLength := readLengthWord(input, 32)
	modulusLength := readLengthWord(input, 64)

	if modulusLength.Sign() == 0 {
		return []byte{}, nil
	}
	if !baseLength.IsUint64() || !exponentLength.IsUint64() || !modulusLength.IsUint64() {
		return nil, ErrInvalidInput
	}
	baseSize := baseLength.Uint64()
	exponentSize := exponentLength.Uint64()
	modulusSize := modulusLength.Uint64()
	if baseSize > maxModExpOperandBytes || exponentSize > maxModExpOperandBytes || modulusSize > maxModExpOperandBytes {
		return nil, ErrInvalidInput
	}

	baseStart := uint64(96)
	exponentStart := baseStart + baseSize
	modulusStart := exponentStart + exponentSize
	base := new(big.Int).SetBytes(readPaddedInput(input, baseStart, baseSize))
	exponent := new(big.Int).SetBytes(readPaddedInput(input, exponentStart, exponentSize))
	modulus := new(big.Int).SetBytes(readPaddedInput(input, modulusStart, modulusSize))
	if modulus.Sign() == 0 {
		return make([]byte, int(modulusSize)), nil
	}

	result := new(big.Int).Exp(base, exponent, modulus)
	output := make([]byte, int(modulusSize))
	encoded := result.Bytes()
	copy(output[len(output)-len(encoded):], encoded)
	return output, nil
}

func readPaddedInput(input []byte, start, size uint64) []byte {
	output := make([]byte, int(size))
	if start >= uint64(len(input)) || size == 0 {
		return output
	}
	available := uint64(len(input)) - start
	if available > size {
		available = size
	}
	copy(output, input[int(start):int(start+available)])
	return output
}

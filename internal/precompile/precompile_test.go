package precompile

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math/big"
	"testing"

	secp256k1 "github.com/decred/dcrd/dcrec/secp256k1/v4"
	secpECDSA "github.com/decred/dcrd/dcrec/secp256k1/v4/ecdsa"
	"golang.org/x/crypto/sha3"

	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func TestIsPrecompileRecognizesOnlyAddressesOneThroughNine(t *testing.T) {
	for address := byte(1); address <= 9; address++ {
		if !IsPrecompile(storage.Address{19: address}) {
			t.Errorf("address 0x%x was not recognized", address)
		}
	}
	for _, address := range []storage.Address{
		{},
		{19: 10},
		{18: 1, 19: 1},
	} {
		if IsPrecompile(address) {
			t.Errorf("address %x was incorrectly recognized as a precompile", address)
		}
	}
}

func TestIdentityCopiesInputAndUsesGas(t *testing.T) {
	address := storage.Address{19: 4}
	input := []byte{0x12, 0x34, 0x56}

	output, gasUsed, handled, err := Execute(address, input, 18)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("Identity address was not handled")
	}
	if !bytes.Equal(output, input) {
		t.Fatalf("output = %x, want %x", output, input)
	}
	if gasUsed != 18 {
		t.Fatalf("gas used = %d, want 18", gasUsed)
	}

	output[0] = 0xFF
	if input[0] != 0x12 {
		t.Fatal("output aliases the input")
	}
}

func TestIdentityRoundsGasByInputWords(t *testing.T) {
	address := storage.Address{19: 4}
	input := make([]byte, 33)

	_, gasUsed, handled, err := Execute(address, input, 21)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("Identity address was not handled")
	}
	if gasUsed != 21 {
		t.Fatalf("gas used = %d, want 21", gasUsed)
	}
}

func TestECRecoverPrecompile(t *testing.T) {
	privateKeyBytes := make([]byte, 32)
	privateKeyBytes[31] = 1
	privateKey := secp256k1.PrivKeyFromBytes(privateKeyBytes)
	messageHash := make([]byte, 32)
	messageHash[0] = 0x42
	compactSignature := secpECDSA.SignCompact(privateKey, messageHash, false)
	if compactSignature[0] != 27 && compactSignature[0] != 28 {
		t.Fatalf("unexpected recovery header %d", compactSignature[0])
	}

	input := make([]byte, 128)
	copy(input[:32], messageHash)
	input[63] = compactSignature[0]
	copy(input[64:128], compactSignature[1:])

	output, gasUsed, handled, err := Execute(storage.Address{19: 1}, input, 3_000)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("ecrecover address was not handled")
	}
	if len(output) != 32 {
		t.Fatalf("output length = %d, want 32", len(output))
	}

	publicKey := privateKey.PubKey().SerializeUncompressed()
	hash := sha3.NewLegacyKeccak256()
	_, _ = hash.Write(publicKey[1:])
	addressHash := hash.Sum(nil)
	want := make([]byte, 32)
	copy(want[12:], addressHash[12:])
	if !bytes.Equal(output, want) {
		t.Fatalf("recovered address = %x, want %x", output, want)
	}
	if gasUsed != 3_000 {
		t.Fatalf("gas used = %d, want 3000", gasUsed)
	}
}

func TestECRecoverOfficialVector(t *testing.T) {
	input := make([]byte, 128)
	msgHash, err := hex.DecodeString("18c547e4f7b0f325ad1e56f57e26c745b09a3e503d86e00e5255ff7f715d3d1c")
	if err != nil {
		t.Fatal(err)
	}
	r, err := hex.DecodeString("73b1693892219d736caba55bdb67216e485557ea6b6af75f37096c9aa6a5a75f")
	if err != nil {
		t.Fatal(err)
	}
	s, err := hex.DecodeString("eeb940b1d03b21e36b0e47e79769f095fe2ab855bd91e3a38756b7d75a9c4549")
	if err != nil {
		t.Fatal(err)
	}
	copy(input[:32], msgHash)
	input[63] = 28
	copy(input[64:96], r)
	copy(input[96:128], s)

	output, gasUsed, handled, err := Execute(storage.Address{19: 1}, input, 3_000)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("ecrecover address was not handled")
	}
	if got, want := hex.EncodeToString(output), "000000000000000000000000a94f5374fce5edbc8e2a8697c15331677e6ebf0b"; got != want {
		t.Fatalf("ecrecover output = %s, want %s", got, want)
	}
	if gasUsed != 3_000 {
		t.Fatalf("gas used = %d, want 3000", gasUsed)
	}
}

func TestECRecoverInvalidSignatureReturnsEmptyOutput(t *testing.T) {
	output, gasUsed, handled, err := Execute(storage.Address{19: 1}, make([]byte, 128), 3_000)
	if err != nil {
		t.Fatalf("invalid signature returned an error: %v", err)
	}
	if !handled {
		t.Fatal("ecrecover address was not handled")
	}
	if len(output) != 0 {
		t.Fatalf("invalid signature output = %x, want empty", output)
	}
	if gasUsed != 3_000 {
		t.Fatalf("gas used = %d, want 3000", gasUsed)
	}
}

func TestSHA256Precompile(t *testing.T) {
	address := storage.Address{19: 2}
	output, gasUsed, handled, err := Execute(address, []byte("abc"), 72)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("SHA-256 address was not handled")
	}
	if got, want := hex.EncodeToString(output), "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"; got != want {
		t.Fatalf("SHA-256 output = %s, want %s", got, want)
	}
	if gasUsed != 72 {
		t.Fatalf("gas used = %d, want 72", gasUsed)
	}
}

func TestRIPEMD160PrecompileReturnsRightPaddedWord(t *testing.T) {
	address := storage.Address{19: 3}
	output, gasUsed, handled, err := Execute(address, []byte("abc"), 720)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("RIPEMD-160 address was not handled")
	}
	if got, want := hex.EncodeToString(output), "0000000000000000000000008eb208f7e05d987a9b044a8e98c6b087f15a0bfc"; got != want {
		t.Fatalf("RIPEMD-160 output = %s, want %s", got, want)
	}
	if gasUsed != 720 {
		t.Fatalf("gas used = %d, want 720", gasUsed)
	}
}

func TestHashPrecompilesRoundGasByInputWords(t *testing.T) {
	input := make([]byte, 33)
	tests := []struct {
		name    string
		address storage.Address
		cost    uint64
	}{
		{name: "SHA-256", address: storage.Address{19: 2}, cost: 84},
		{name: "RIPEMD-160", address: storage.Address{19: 3}, cost: 840},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, gasUsed, handled, err := Execute(test.address, input, test.cost)
			if err != nil {
				t.Fatalf("Execute returned error: %v", err)
			}
			if !handled {
				t.Fatal("precompile address was not handled")
			}
			if gasUsed != test.cost {
				t.Fatalf("gas used = %d, want %d", gasUsed, test.cost)
			}
		})
	}
}

func TestIdentityOutOfGas(t *testing.T) {
	address := storage.Address{19: 4}

	output, gasUsed, handled, err := Execute(address, []byte{0x01}, 17)
	if !errors.Is(err, ErrOutOfGas) {
		t.Fatalf("error = %v, want ErrOutOfGas", err)
	}
	if !handled {
		t.Fatal("Identity address was not handled")
	}
	if output != nil {
		t.Fatalf("output = %x, want nil", output)
	}
	if gasUsed != 17 {
		t.Fatalf("gas used = %d, want 17", gasUsed)
	}
}

func TestModExpPrecompile(t *testing.T) {
	input := make([]byte, 192)
	setWord(input, 0, "32")
	setWord(input, 32, "32")
	setWord(input, 64, "32")
	setWord(input, 96, "2")
	setWord(input, 128, "5")
	setWord(input, 160, "13")

	output, gasUsed, handled, err := Execute(storage.Address{19: 5}, input, 102)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("ModExp address was not handled")
	}
	want := make([]byte, 32)
	want[31] = 6
	if !bytes.Equal(output, want) {
		t.Fatalf("ModExp output = %x, want %x", output, want)
	}
	if gasUsed != 102 {
		t.Fatalf("gas used = %d, want 102", gasUsed)
	}
}

func TestModExpEIP198CaseOne(t *testing.T) {
	input := make([]byte, 161)
	setWord(input, 0, "1")
	setWord(input, 32, "32")
	setWord(input, 64, "32")
	input[96] = 3
	exponent, err := hex.DecodeString("fffffffffffffffffffffffffffffffffffffffffffffffffffffffefffffc2e")
	if err != nil {
		t.Fatal(err)
	}
	modulus, err := hex.DecodeString("fffffffffffffffffffffffffffffffffffffffffffffffffffffffefffffc2f")
	if err != nil {
		t.Fatal(err)
	}
	copy(input[97:129], exponent)
	copy(input[129:161], modulus)

	output, gasUsed, handled, err := Execute(storage.Address{19: 5}, input, 13_056)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("ModExp address was not handled")
	}
	want := make([]byte, 32)
	want[31] = 1
	if !bytes.Equal(output, want) {
		t.Fatalf("EIP-198 case 1 output = %x, want %x", output, want)
	}
	if gasUsed != 13_056 {
		t.Fatalf("gas used = %d, want 13056", gasUsed)
	}
}

func TestModExpOutOfGas(t *testing.T) {
	input := make([]byte, 192)
	setWord(input, 0, "32")
	setWord(input, 32, "32")
	setWord(input, 64, "32")
	setWord(input, 96, "2")
	setWord(input, 128, "5")
	setWord(input, 160, "13")

	_, gasUsed, handled, err := Execute(storage.Address{19: 5}, input, 101)
	if !errors.Is(err, ErrOutOfGas) {
		t.Fatalf("error = %v, want ErrOutOfGas", err)
	}
	if !handled || gasUsed != 101 {
		t.Fatalf("handled/gasUsed = %v/%d, want true/101", handled, gasUsed)
	}
}

func TestBlake2FPrecompileMatchesEIP152Vector(t *testing.T) {
	input := make([]byte, 213)
	input[3] = 12
	state, err := hex.DecodeString("48c9bdf267e6096a3ba7ca8485ae67bb2bf894fe72f36e3cf1361d5f3af54fa5d182e6ad7f520e511f6c3e2b8c68059b6bbd41fbabd9831f79217e1319cde05b")
	if err != nil {
		t.Fatal(err)
	}
	copy(input[4:68], state)
	copy(input[68:71], []byte("abc"))
	input[196] = 3
	input[212] = 1

	output, gasUsed, handled, err := Execute(storage.Address{19: 9}, input, 12)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("Blake2F address was not handled")
	}
	want, err := hex.DecodeString("ba80a53f981c4d0d6a2797b69f12f6e94c212f14685ac4b74b12bb6fdbffa2d17d87c5392aab792dc252d5de4533cc9518d38aa8dbf1925ab92386edd4009923")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(output, want) {
		t.Fatalf("Blake2F output = %x, want %x", output, want)
	}
	if gasUsed != 12 {
		t.Fatalf("gas used = %d, want 12", gasUsed)
	}
}

func TestBlake2FRejectsMalformedInput(t *testing.T) {
	input := make([]byte, 213)
	input[3] = 12
	input[212] = 2

	_, gasUsed, handled, err := Execute(storage.Address{19: 9}, input, 12)
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
	if !handled || gasUsed != 12 {
		t.Fatalf("handled/gasUsed = %v/%d, want true/12", handled, gasUsed)
	}
}

func TestBNAddPrecompileAddsGeneratorAndInfinity(t *testing.T) {
	input := make([]byte, 128)
	setWord(input, 0, "1")
	setWord(input, 32, "2")

	output, gasUsed, handled, err := Execute(storage.Address{19: 6}, input, 150)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("BN add address was not handled")
	}
	if !bytes.Equal(output, input[:64]) {
		t.Fatalf("BN add output = %x, want generator encoding %x", output, input[:64])
	}
	if gasUsed != 150 {
		t.Fatalf("gas used = %d, want 150", gasUsed)
	}
}

func TestBNScalarMulPrecompileMultipliesByOne(t *testing.T) {
	input := make([]byte, 96)
	setWord(input, 0, "1")
	setWord(input, 32, "2")
	setWord(input, 64, "1")

	output, gasUsed, handled, err := Execute(storage.Address{19: 7}, input, 6_000)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("BN scalar multiplication address was not handled")
	}
	if !bytes.Equal(output, input[:64]) {
		t.Fatalf("BN scalar multiplication output = %x, want generator encoding %x", output, input[:64])
	}
	if gasUsed != 6_000 {
		t.Fatalf("gas used = %d, want 6000", gasUsed)
	}
}

func TestBNPairingPrecompile(t *testing.T) {
	input := make([]byte, 192)
	setWord(input, 0, "1")
	setWord(input, 32, "2")
	setWord(input, 64, "11559732032986387107991004021392285783925812861821192530917403151452391805634")
	setWord(input, 96, "10857046999023057135944570762232829481370756359578518086990519993285655852781")
	setWord(input, 128, "4082367875863433681332203403145435568316851327593401208105741076214120093531")
	setWord(input, 160, "8495653923123431417604973247489272438418190587263600148770280649306958101930")

	output, gasUsed, handled, err := Execute(storage.Address{19: 8}, input, 79_000)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("BN pairing address was not handled")
	}
	if len(output) != 32 || output[31] != 0 {
		t.Fatalf("pairing output = %x, want a 32-byte false result", output)
	}
	if gasUsed != 79_000 {
		t.Fatalf("gas used = %d, want 79000", gasUsed)
	}
}

func TestBNPairingGeneratorAndItsInverseIsTrue(t *testing.T) {
	input := make([]byte, 384)
	for _, offset := range []int{0, 192} {
		setWord(input, offset+32, "2")
		setWord(input, offset+64, "11559732032986387107991004021392285783925812861821192530917403151452391805634")
		setWord(input, offset+96, "10857046999023057135944570762232829481370756359578518086990519993285655852781")
		setWord(input, offset+128, "4082367875863433681332203403145435568316851327593401208105741076214120093531")
		setWord(input, offset+160, "8495653923123431417604973247489272438418190587263600148770280649306958101930")
	}
	setWord(input, 0, "1")
	setWord(input, 192, "1")
	setWord(input, 224, "21888242871839275222246405745257275088696311157297823662689037894645226208581")

	output, gasUsed, handled, err := Execute(storage.Address{19: 8}, input, 113_000)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("BN pairing address was not handled")
	}
	if len(output) != 32 || output[31] != 1 {
		t.Fatalf("inverse-pair output = %x, want a 32-byte true result", output)
	}
	if gasUsed != 113_000 {
		t.Fatalf("gas used = %d, want 113000", gasUsed)
	}
}

func TestBNPairingEmptyInputIsTrue(t *testing.T) {
	output, gasUsed, handled, err := Execute(storage.Address{19: 8}, nil, 45_000)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if !handled {
		t.Fatal("BN pairing address was not handled")
	}
	if len(output) != 32 || output[31] != 1 {
		t.Fatalf("empty pairing output = %x, want a 32-byte true result", output)
	}
	if gasUsed != 45_000 {
		t.Fatalf("gas used = %d, want 45000", gasUsed)
	}
}

func TestBNPairingRejectsMalformedInputAndConsumesGas(t *testing.T) {
	output, gasUsed, handled, err := Execute(storage.Address{19: 8}, []byte{1}, 45_000)
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("error = %v, want ErrInvalidInput", err)
	}
	if !handled {
		t.Fatal("BN pairing address was not handled")
	}
	if output != nil || gasUsed != 45_000 {
		t.Fatalf("output = %x, gas used = %d; want nil and all gas", output, gasUsed)
	}
}

func setWord(output []byte, offset int, decimal string) {
	value, ok := new(big.Int).SetString(decimal, 10)
	if !ok {
		panic("invalid test integer")
	}
	encoded := value.Bytes()
	copy(output[offset+32-len(encoded):offset+32], encoded)
}

func TestUnknownAddressIsNotHandled(t *testing.T) {
	address := storage.Address{19: 10}

	output, gasUsed, handled, err := Execute(address, []byte{0xAB}, 100)
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	if handled {
		t.Fatal("unknown address was handled as a precompile")
	}
	if output != nil || gasUsed != 0 {
		t.Fatalf("output = %x, gas used = %d; want nil and 0", output, gasUsed)
	}
}

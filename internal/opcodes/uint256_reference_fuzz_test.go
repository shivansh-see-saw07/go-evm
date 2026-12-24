package opcodes

import (
	"math/big"
	"testing"

	"github.com/holiman/uint256"
	"github.com/shivansh-see-saw07/go-evm/internal/stack"
)

var (
	u256Modulus = new(big.Int).Lsh(big.NewInt(1), 256)
	u256Mask    = new(big.Int).Sub(new(big.Int).Set(u256Modulus), big.NewInt(1))
	u256SignBit = new(big.Int).Lsh(big.NewInt(1), 255)
)

func FuzzUint256OperationsMatchEVMBigIntReference(f *testing.F) {
	zero := u256Bytes(big.NewInt(0))
	one := u256Bytes(big.NewInt(1))
	two := u256Bytes(big.NewInt(2))
	max := u256Bytes(new(big.Int).Set(u256Mask))
	minSigned := u256Bytes(new(big.Int).Set(u256SignBit))
	minusOne := u256Bytes(new(big.Int).Set(u256Mask))
	shift255 := u256Bytes(big.NewInt(255))
	shift256 := u256Bytes(big.NewInt(256))

	f.Add(zero, zero, zero, zero)
	f.Add(one, two, one, zero)
	f.Add(max, one, zero, shift256)
	f.Add(minSigned, minusOne, max, shift255)
	f.Add(two, zero, one, shift256)

	f.Fuzz(func(t *testing.T, aBytes, bBytes, modulusBytes, shiftBytes []byte) {
		a := fuzzUint256(aBytes)
		b := fuzzUint256(bBytes)
		modulus := fuzzUint256(modulusBytes)
		shiftArg := fuzzUint256(shiftBytes)
		aBig, bBig, modulusBig := a.ToBig(), b.ToBig(), modulus.ToBig()

		checkUint256Result(t, "ADD", new(uint256.Int).Add(a, b), new(big.Int).Add(aBig, bBig))
		checkUint256Result(t, "MUL", new(uint256.Int).Mul(a, b), new(big.Int).Mul(aBig, bBig))
		checkUint256Result(t, "SUB", new(uint256.Int).Sub(a, b), new(big.Int).Sub(aBig, bBig))

		wantDiv := new(big.Int)
		wantMod := new(big.Int)
		if bBig.Sign() != 0 {
			wantDiv.Quo(aBig, bBig)
			wantMod.Mod(aBig, bBig)
		}
		checkUint256Result(t, "DIV", new(uint256.Int).Div(a, b), wantDiv)
		checkUint256Result(t, "MOD", new(uint256.Int).Mod(a, b), wantMod)

		aSigned, bSigned := signedUint256(aBig), signedUint256(bBig)
		wantSDiv, wantSMod := new(big.Int), new(big.Int)
		if bSigned.Sign() != 0 {
			wantSDiv.Quo(aSigned, bSigned)
			wantSMod.Rem(aSigned, bSigned)
		}
		checkUint256Result(t, "SDIV", new(uint256.Int).SDiv(a, b), wantSDiv)
		checkUint256Result(t, "SMOD", new(uint256.Int).SMod(a, b), wantSMod)

		wantAddMod, wantMulMod := new(big.Int), new(big.Int)
		if modulusBig.Sign() != 0 {
			wantAddMod.Add(aBig, bBig).Mod(wantAddMod, modulusBig)
			wantMulMod.Mul(aBig, bBig).Mod(wantMulMod, modulusBig)
		}
		checkUint256Result(t, "ADDMOD", new(uint256.Int).AddMod(a, b, modulus), wantAddMod)
		checkUint256Result(t, "MULMOD", new(uint256.Int).MulMod(a, b, modulus), wantMulMod)

		wantExp := new(big.Int).Exp(aBig, bBig, u256Modulus)
		checkUint256Result(t, "EXP", new(uint256.Int).Exp(a, b), wantExp)

		if got, want := a.Lt(b), aBig.Cmp(bBig) < 0; got != want {
			t.Errorf("LT(%x, %x) = %t, want %t", aBytes, bBytes, got, want)
		}
		if got, want := a.Gt(b), aBig.Cmp(bBig) > 0; got != want {
			t.Errorf("GT(%x, %x) = %t, want %t", aBytes, bBytes, got, want)
		}
		if got, want := a.Eq(b), aBig.Cmp(bBig) == 0; got != want {
			t.Errorf("EQ(%x, %x) = %t, want %t", aBytes, bBytes, got, want)
		}
		if got, want := a.IsZero(), aBig.Sign() == 0; got != want {
			t.Errorf("ISZERO(%x) = %t, want %t", aBytes, got, want)
		}
		if got, want := a.Slt(b), aSigned.Cmp(bSigned) < 0; got != want {
			t.Errorf("SLT(%x, %x) = %t, want %t", aBytes, bBytes, got, want)
		}
		if got, want := a.Sgt(b), aSigned.Cmp(bSigned) > 0; got != want {
			t.Errorf("SGT(%x, %x) = %t, want %t", aBytes, bBytes, got, want)
		}

		checkUint256Result(t, "AND", new(uint256.Int).And(a, b), new(big.Int).And(aBig, bBig))
		checkUint256Result(t, "OR", new(uint256.Int).Or(a, b), new(big.Int).Or(aBig, bBig))
		checkUint256Result(t, "XOR", new(uint256.Int).Xor(a, b), new(big.Int).Xor(aBig, bBig))
		checkUint256Result(t, "NOT", new(uint256.Int).Not(a), new(big.Int).Xor(aBig, u256Mask))

		wantByte := new(big.Int)
		if shiftArg.Cmp(uint256.NewInt(32)) < 0 {
			index := shiftArg.Uint64()
			wantByte.Rsh(aBig, uint(8*(31-index))).And(wantByte, big.NewInt(255))
		}
		checkUint256Result(t, "BYTE", new(uint256.Int).Set(a).Byte(shiftArg), wantByte)

		signedByte := new(uint256.Int).ExtendSign(a, shiftArg)
		wantSignExtend := referenceSignExtend(aBig, shiftArg.ToBig())
		checkUint256Result(t, "SIGNEXTEND", signedByte, wantSignExtend)

		shift := uint(256)
		if shiftArg.Cmp(uint256.NewInt(256)) < 0 {
			shift = uint(shiftArg.Uint64())
		}
		wantLeft := new(big.Int).Lsh(aBig, shift)
		wantRight := new(big.Int).Rsh(aBig, shift)
		wantArithmeticRight := new(big.Int).Rsh(aSigned, shift)
		checkUint256Result(t, "SHL", new(uint256.Int).Lsh(a, shift), wantLeft)
		checkUint256Result(t, "SHR", new(uint256.Int).Rsh(a, shift), wantRight)
		checkUint256Result(t, "SAR", new(uint256.Int).SRsh(a, shift), wantArithmeticRight)

		checkImplementedArithmeticOpcodes(t, aBig, bBig)
		checkImplementedWordOpcodes(t, aBig, bBig, shiftArg.ToBig())
	})
}

type arithmeticOpcodeCase struct {
	name string
	run  func(*stack.Stack) error
	want *big.Int
}

func checkImplementedWordOpcodes(t *testing.T, bottom, top, shift *big.Int) {
	t.Helper()

	wantLT := uint64(0)
	if top.Cmp(bottom) < 0 {
		wantLT = 1
	}
	checkOpcodeResult(t, "LT opcode", OpLt, wantUint256(wantLT), bottom, top)

	wantEQ := uint64(0)
	if top.Cmp(bottom) == 0 {
		wantEQ = 1
	}
	checkOpcodeResult(t, "EQ opcode", OpEq, wantUint256(wantEQ), bottom, top)

	wantIsZero := uint64(0)
	if bottom.Sign() == 0 {
		wantIsZero = 1
	}
	checkOpcodeResult(t, "ISZERO opcode", OpIsZero, wantUint256(wantIsZero), bottom)
	checkOpcodeResult(t, "AND opcode", OpAnd, new(big.Int).And(bottom, top), bottom, top)

	wantShiftLeft, wantShiftRight := new(big.Int), new(big.Int)
	if shift.BitLen() < 9 {
		wantShiftLeft.Lsh(bottom, uint(shift.Uint64()))
		wantShiftRight.Rsh(bottom, uint(shift.Uint64()))
	}
	checkOpcodeResult(t, "SHL opcode", OpShl, wantShiftLeft, bottom, shift)
	checkOpcodeResult(t, "SHR opcode", OpShr, wantShiftRight, bottom, shift)
}

func checkOpcodeResult(t *testing.T, name string, opcode byte, want *big.Int, pushed ...*big.Int) {
	t.Helper()
	wordStack := stack.NewStack()
	for _, value := range pushed {
		wordStack.Push(testWordFromBig(value))
	}
	if err := Execute(opcode, &ExecutionContext{Stack: wordStack}); err != nil {
		t.Fatalf("%s failed: %v", name, err)
	}
	got := mustPopForTest(t, wordStack)
	if got.ToBig().Cmp(normalizeUint256(want)) != 0 {
		t.Errorf("%s = %x, want %x", name, got, normalizeUint256(want))
	}
}

func wantUint256(value uint64) *big.Int {
	return new(big.Int).SetUint64(value)
}

func checkImplementedArithmeticOpcodes(t *testing.T, bottom, top *big.Int) {
	t.Helper()
	cases := []arithmeticOpcodeCase{
		{name: "ADD opcode", run: Add, want: new(big.Int).Add(bottom, top)},
		{name: "MUL opcode", run: Mul, want: new(big.Int).Mul(bottom, top)},
		{name: "SUB opcode", run: Sub, want: new(big.Int).Sub(top, bottom)},
	}
	if bottom.Sign() == 0 {
		cases = append(cases,
			arithmeticOpcodeCase{name: "DIV opcode by zero", run: Div, want: new(big.Int)},
			arithmeticOpcodeCase{name: "MOD opcode by zero", run: Mod, want: new(big.Int)},
		)
	} else {
		cases = append(cases,
			arithmeticOpcodeCase{name: "DIV opcode", run: Div, want: new(big.Int).Quo(top, bottom)},
			arithmeticOpcodeCase{name: "MOD opcode", run: Mod, want: new(big.Int).Mod(top, bottom)},
		)
	}

	for _, testCase := range cases {
		s := stack.NewStack()
		s.Push(testWordFromBig(bottom))
		s.Push(testWordFromBig(top))
		if err := testCase.run(s); err != nil {
			t.Fatalf("%s failed: %v", testCase.name, err)
		}
		got := mustPopForTest(t, s)
		want := normalizeUint256(testCase.want)
		if got.ToBig().Cmp(want) != 0 {
			t.Errorf("%s(%x, %x) = %x, want %x", testCase.name, bottom, top, got, want)
		}
	}
}

func fuzzUint256(input []byte) *uint256.Int {
	if len(input) > 32 {
		input = input[len(input)-32:]
	}
	value := new(big.Int).SetBytes(input)
	value.Mod(value, u256Modulus)
	result := new(uint256.Int)
	if overflow := result.SetFromBig(value); overflow {
		panic("normalized uint256 unexpectedly overflowed")
	}
	return result
}

func checkUint256Result(t *testing.T, operation string, got *uint256.Int, want *big.Int) {
	t.Helper()
	want = normalizeUint256(want)
	if got.ToBig().Cmp(want) != 0 {
		t.Errorf("%s = %x, want %x", operation, got, want)
	}
}

func normalizeUint256(value *big.Int) *big.Int {
	return new(big.Int).Mod(new(big.Int).Set(value), u256Modulus)
}

func signedUint256(value *big.Int) *big.Int {
	result := new(big.Int).Set(value)
	if result.Bit(255) != 0 {
		result.Sub(result, u256Modulus)
	}
	return result
}

func referenceSignExtend(value, byteIndex *big.Int) *big.Int {
	if byteIndex.Cmp(big.NewInt(32)) >= 0 {
		return new(big.Int).Set(value)
	}
	bit := uint(byteIndex.Uint64()*8 + 7)
	mask := new(big.Int).Lsh(big.NewInt(1), bit+1)
	mask.Sub(mask, big.NewInt(1))
	if value.Bit(int(bit)) != 0 {
		mask.Xor(mask, u256Mask)
		return new(big.Int).Or(value, mask)
	}
	return new(big.Int).And(value, mask)
}

func u256Bytes(value *big.Int) []byte {
	encoded := make([]byte, 32)
	value.FillBytes(encoded)
	return encoded
}

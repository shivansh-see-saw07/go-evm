package gas

import "github.com/shivansh-see-saw07/go-evm/internal/opcodes"

func OpcodeCost(opcode byte) (uint64, bool) {
	switch opcode {
	case opcodes.OpAdd, opcodes.OpSub, opcodes.OpPush1,
		opcodes.OpLt, opcodes.OpEq, opcodes.OpIsZero, opcodes.OpAnd, opcodes.OpShl, opcodes.OpShr:
		return 3, true
	case opcodes.OpMul, opcodes.OpDiv, opcodes.OpMod:
		return 5, true
	case opcodes.OpJump:
		return 8, true // high cost because eth ne bola hain , mainly to account for the validation work and to limit resource abuse
	case opcodes.OpJumpi:
		return 10, true
	case opcodes.OpKeccak256:
		return 30, true
	case opcodes.OpPop:
		return 2, true
	case opcodes.OpDup1, opcodes.OpSwap1:
		return 3, true
	case opcodes.OpJumpDest:
		return 1, true
	case opcodes.OpReturn, opcodes.OpRevert:
		return 0, true
	case opcodes.OpSload:
		return 100, true
	case opcodes.OpSstore: // temp will refine once the tran/state model is taiyaar
		return 20_000, true
	case opcodes.OpCall:
		return 700, true
	case opcodes.OpCreate:
		return 32_000, true
	case opcodes.OpMload, opcodes.OpMstore, opcodes.OpCallDataLoad, opcodes.OpCallDataCopy:
		return 3, true
	case opcodes.OpCallDataSize, opcodes.OpAddress, opcodes.OpCaller, opcodes.OpCallValue:
		return 2, true
	default:
		return 0, false

	}
}

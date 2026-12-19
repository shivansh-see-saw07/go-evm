package gas

import "github.com/shivansh-see-saw07/go-evm/internal/opcodes"

func OpcodeCost(opcode byte) (uint64, bool) {
	switch opcode {
	case opcodes.OpAdd, opcodes.OpSub, opcodes.OpPush1:
		return 3, true
	case opcodes.OpMul, opcodes.OpDiv, opcodes.OpMod:
		return 5, true
	case opcodes.OpJump:
		return 8, true // high cost because eth ne bola hain , mainly to account for the validation work and to limit resource abuse
	case opcodes.OpJumpDest:
		return 1, true
	case opcodes.OpReturn, opcodes.OpRevert:
		return 0, true
	case opcodes.OpSload:
		return 100, true
	case opcodes.OpSstore: // temp will refine once the tran/state model is taiyaar
		return 20_000, true
	default:
		return 0, false

	}
}

package opcodes

import "fmt"

func Jump(ctx *ExecutionContext) error {
	destination := ctx.Stack.Pop()

	if !destination.IsUint64() {
		return fmt.Errorf("Invalid jump destination:%s", destination)
	}
	target := destination.Uint64()
	if !isValidJumpDestination(ctx.Code, target) {
		return fmt.Errorf("invalid jump destination: %d", target)
	}
	ctx.PC = target
	return nil

}
func JumpDest(ctx *ExecutionContext) error {
	return nil
}
func isValidJumpDestination(code []byte, target uint64) bool {
	for pc := uint64(0); pc < uint64(len(code)); {
		opcode := code[pc]

		if opcode == OpJumpDest && pc == target {
			return true
		}
		pc++
		if opcode >= OpPush1 && opcode <= 0x7f {
			pc += uint64(opcode - OpPush1 + 1)
		}
	}
	return false
}

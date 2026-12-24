package opcodes

import "fmt"

func Jump(ctx *ExecutionContext) error {
	destination, err := popStackValue(ctx.Stack, "JUMP destination")
	if err != nil {
		return err
	}

	if !destination.IsUint64() {
		return fmt.Errorf("invalid jump destination: %v", destination)
	}
	target := destination.Uint64()
	if !isValidJumpDestination(ctx.Code, target) {
		return fmt.Errorf("invalid jump destination: %d", target)
	}
	ctx.PC = target
	return nil
}

func Jumpi(ctx *ExecutionContext) error {
	destination, err := popStackValue(ctx.Stack, "JUMPI destination")
	if err != nil {
		return err
	}
	condition, err := popStackValue(ctx.Stack, "JUMPI condition")
	if err != nil {
		return err
	}
	if condition.Sign() == 0 {
		return nil
	}
	if !destination.IsUint64() {
		return fmt.Errorf("invalid conditional jump destination: %v", destination)
	}
	target := destination.Uint64()
	if !isValidJumpDestination(ctx.Code, target) {
		return fmt.Errorf("invalid conditional jump destination: %d", target)
	}
	ctx.PC = target
	return nil
}

func JumpDest(ctx *ExecutionContext) error { return nil }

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

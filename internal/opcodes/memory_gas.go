package opcodes

import "fmt"

type memoryRange struct {
	offset uint64
	size   uint64
}

// expandMemory charges the incremental EVM memory cost once for all ranges
// touched by an opcode, then grows the frame memory. Zero-sized ranges are
// ignored, as required by EVM memory semantics.
func expandMemory(ctx *ExecutionContext, ranges ...memoryRange) error {
	if ctx.Memory == nil {
		return fmt.Errorf("memory is unavailable")
	}

	var end uint64
	for _, memoryRange := range ranges {
		if memoryRange.size == 0 {
			continue
		}
		if err := validateMemoryRange(memoryRange.offset, memoryRange.size); err != nil {
			return err
		}
		rangeEnd := memoryRange.offset + memoryRange.size
		if rangeEnd > end {
			end = rangeEnd
		}
	}
	if end == 0 {
		return nil
	}

	cost, err := ctx.Memory.ExpansionCost(0, end)
	if err != nil {
		return err
	}
	if ctx.Gas != nil {
		if err := ctx.Gas.Consume(cost); err != nil {
			return err
		}
	}
	return ctx.Memory.Expand(0, end)
}

func copyWordGas(size uint64) (uint64, error) {
	words := size / 32
	if size%32 != 0 {
		words++
	}
	if words > ^uint64(0)/3 {
		return 0, fmt.Errorf("copy gas overflows uint64")
	}
	return words * 3, nil
}

package gas

import (
	"errors"
	"testing"
)

func TestConsumeTracksGas(t *testing.T) {
	meter := NewMeter(10)

	if err := meter.Consume(3); err != nil {
		t.Fatalf("Consume returned an error: %v", err)
	}

	if meter.Used() != 3 {
		t.Fatalf("Used() = %d, want 3", meter.Used())
	}
	if meter.Remaining() != 7 {
		t.Fatalf("Remaining() = %d, want 7", meter.Remaining())
	}
}

func TestConsumeOutOfGasUsesAllRemainingGas(t *testing.T) {
	meter := NewMeter(5)

	err := meter.Consume(6)
	if !errors.Is(err, ErrOutOfGas) {
		t.Fatalf("Consume error = %v, want ErrOutOfGas", err)
	}

	if meter.Used() != 5 {
		t.Fatalf("Used() = %d, want 5", meter.Used())
	}
	if meter.Remaining() != 0 {
		t.Fatalf("Remaining() = %d, want 0", meter.Remaining())
	}
}

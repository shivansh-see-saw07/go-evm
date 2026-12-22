package core

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type wordExecutionSnapshot struct {
	GasUsed      uint64 `json:"gas_used"`
	GasRemaining uint64 `json:"gas_remaining"`
	Reverted     bool   `json:"reverted"`
	Storage      string `json:"storage_slot_1"`
	Balance      string `json:"balance"`
	Nonce        uint64 `json:"nonce"`
	Code         string `json:"code"`
}

func TestUint256ExecutionMatchesLegacyMathBigSnapshot(t *testing.T) {
	address := storage.Address{19: 0xA1}
	code := []byte{
		opcodes.OpPush1, 40,
		opcodes.OpPush1, 2,
		opcodes.OpAdd,
		opcodes.OpPush1, 1,
		opcodes.OpSstore,
	}
	state := storage.NewMemoryState()
	if err := state.SetBalance(address, storage.Word{31: 9}); err != nil {
		t.Fatal(err)
	}
	if err := state.SetNonce(address, 7); err != nil {
		t.Fatal(err)
	}
	if err := state.SetCode(address, code); err != nil {
		t.Fatal(err)
	}

	result, err := RunWithState(code, 100_000, state, address)
	if err != nil {
		t.Fatalf("RunWithState: %v", err)
	}
	stored, err := state.GetStorage(address, storage.Word{31: 1})
	if err != nil {
		t.Fatalf("GetStorage: %v", err)
	}
	balance, err := state.GetBalance(address)
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}
	nonce, err := state.GetNonce(address)
	if err != nil {
		t.Fatalf("GetNonce: %v", err)
	}
	storedCode, err := state.GetCode(address)
	if err != nil {
		t.Fatalf("GetCode: %v", err)
	}

	snapshot := wordExecutionSnapshot{
		GasUsed:      result.GasUsed,
		GasRemaining: result.GasRemaining,
		Reverted:     result.Reverted,
		Storage:      hex.EncodeToString(stored[:]),
		Balance:      hex.EncodeToString(balance[:]),
		Nonce:        nonce,
		Code:         hex.EncodeToString(storedCode),
	}
	encoded, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		t.Fatalf("marshal snapshot: %v", err)
	}
	encoded = append(encoded, '\n')

	if outputPath := os.Getenv("WRITE_WORD_EXECUTION_SNAPSHOT"); outputPath != "" {
		if err := os.WriteFile(outputPath, encoded, 0o644); err != nil {
			t.Fatalf("write snapshot: %v", err)
		}
		return
	}

	expected, err := os.ReadFile("testdata/uint256_word_execution_legacy.json")
	if err != nil {
		t.Fatalf("read legacy math/big snapshot: %v", err)
	}
	if !bytes.Equal(encoded, expected) {
		t.Fatalf("execution snapshot differs from legacy math/big run\n got: %s\nwant: %s", encoded, expected)
	}
}

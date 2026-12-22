package blockstm

import (
	"fmt"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func BenchmarkComputeHeavyExecuteBlock(b *testing.B) {
	for _, workPerTransaction := range []int{1, 8, 64, 255} {
		code := keccakLoopCode(workPerTransaction)
		for _, blockSize := range []int{8, 32, 64} {
			contract := storage.Address{19: 200}
			transactions := computeTransactions(blockSize, contract)

			b.Run(fmt.Sprintf("work=%03d/block=%03d/serial", workPerTransaction, blockSize), func(b *testing.B) {
				benchmarkComputeHeavyBlock(b, code, contract, transactions, 0)
			})
			for _, workers := range []int{1, 2, 4, 8} {
				b.Run(fmt.Sprintf("work=%03d/block=%03d/blockstm-%d-workers", workPerTransaction, blockSize, workers), func(b *testing.B) {
					benchmarkComputeHeavyBlock(b, code, contract, transactions, workers)
				})
			}
		}
	}
}

func benchmarkComputeHeavyBlock(
	b *testing.B,
	code []byte,
	contract storage.Address,
	transactions []core.Transaction,
	workers int,
) {
	b.ReportAllocs()
	var totalGas uint64
	var totalReexecutions uint64
	for iteration := 0; iteration < b.N; iteration++ {
		state := storage.NewMemoryState()
		if err := state.SetCode(contract, code); err != nil {
			b.Fatal(err)
		}
		if workers == 0 {
			for index, transaction := range transactions {
				result, err := core.ProcessTransaction(state, transaction)
				if err != nil {
					b.Fatalf("serial transaction %d: %v", index, err)
				}
				totalGas += result.GasUsed
			}
			continue
		}

		result, err := ExecuteBlock(state, transactions, workers)
		if err != nil {
			b.Fatalf("ExecuteBlock with %d workers: %v", workers, err)
		}
		for _, transactionResult := range result.Transactions {
			totalGas += transactionResult.GasUsed
		}
		for _, count := range result.Reexecutions {
			totalReexecutions += count
		}
	}
	b.ReportMetric(float64(totalGas)/float64(b.N), "gas/block")
	if workers > 0 {
		b.ReportMetric(float64(totalReexecutions)/float64(b.N), "reexec/block")
	}
}

func computeTransactions(blockSize int, contract storage.Address) []core.Transaction {
	transactions := make([]core.Transaction, blockSize)
	for index := range transactions {
		sender := storage.Address{18: 1, 19: byte(index + 1)}
		target := contract
		transactions[index] = core.Transaction{
			From:     sender,
			To:       &target,
			Nonce:    0,
			GasLimit: 1_000_000,
		}
	}
	return transactions
}

func keccakLoopCode(iterations int) []byte {
	if iterations < 1 || iterations > 255 {
		panic("KECCAK loop iterations must be between 1 and 255")
	}
	const loopDestination = byte(2)
	return []byte{
		opcodes.OpPush1, byte(iterations),
		opcodes.OpJumpDest,
		opcodes.OpPush1, 32,
		opcodes.OpPush1, 0,
		opcodes.OpKeccak256,
		opcodes.OpPop,
		opcodes.OpDup1,
		opcodes.OpPush1, 1,
		opcodes.OpSwap1,
		opcodes.OpSub,
		opcodes.OpSwap1,
		opcodes.OpPop,
		opcodes.OpDup1,
		opcodes.OpPush1, loopDestination,
		opcodes.OpJumpi,
		opcodes.OpPop,
	}
}

func TestKeccakLoopCodeExecutesTheRequestedIterations(t *testing.T) {
	for _, iterations := range []int{1, 2, 17, 255} {
		t.Run(fmt.Sprintf("iterations=%d", iterations), func(t *testing.T) {
			result, err := core.RunWithState(keccakLoopCode(iterations), 1_000_000, storage.NewMemoryState(), storage.Address{})
			if err != nil {
				t.Fatalf("RunWithState: %v", err)
			}
			wantGas := uint64(5 + 78*iterations)
			if result.GasUsed != wantGas {
				t.Fatalf("gas used = %d, want %d", result.GasUsed, wantGas)
			}

		})
	}
}

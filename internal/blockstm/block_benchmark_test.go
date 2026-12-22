package blockstm

import (
	"fmt"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

func BenchmarkExecuteBlock(b *testing.B) {
	b.Run("independent", func(b *testing.B) {
		benchmarkExecuteBlock(b, false)
	})
	b.Run("hot-sender", func(b *testing.B) {
		benchmarkExecuteBlock(b, true)
	})
}

func benchmarkExecuteBlock(b *testing.B, sharedSender bool) {
	const blockSize = 32
	transactions := make([]core.Transaction, blockSize)
	senders := make([]storage.Address, blockSize)
	for i := 0; i < blockSize; i++ {
		sender := storage.Address{19: byte(i + 1)}
		if sharedSender {
			sender = storage.Address{19: 1}
		}
		senders[i] = sender
		recipient := storage.Address{18: 1, 19: byte(i + 1)}
		nonce := uint64(0)
		if sharedSender {
			nonce = uint64(i)
		}
		transactions[i] = core.Transaction{
			From:     sender,
			To:       &recipient,
			Nonce:    nonce,
			Value:    storage.Word{31: 1},
			GasLimit: 30_000,
		}
	}

	for _, mode := range []struct {
		name    string
		workers int
		serial  bool
	}{
		{name: "serial", serial: true},
		{name: "blockstm-4-workers", workers: 4},
	} {
		b.Run(mode.name, func(b *testing.B) {
			b.ReportAllocs()
			var totalReexecutions uint64
			for i := 0; i < b.N; i++ {
				state := storage.NewMemoryState()
				if sharedSender {
					if err := state.SetBalance(senders[0], storage.Word{31: blockSize + 1}); err != nil {
						b.Fatal(err)
					}
				} else {
					for _, sender := range senders {
						if err := state.SetBalance(sender, storage.Word{31: 2}); err != nil {
							b.Fatal(err)
						}
					}
				}

				if mode.serial {
					for txIndex, transaction := range transactions {
						if _, err := core.ProcessTransaction(state, transaction); err != nil {
							b.Fatalf("serial transaction %d: %v", txIndex, err)
						}
					}
					continue
				}
				result, err := ExecuteBlock(state, transactions, mode.workers)
				if err != nil {
					b.Fatalf("execute block: %v", err)
				}
				for _, count := range result.Reexecutions {
					totalReexecutions += count
				}
			}
			b.ReportMetric(float64(totalReexecutions)/float64(b.N), "reexec/block")
		})
	}
}

func BenchmarkExecuteBlockRuntimeStorageSlots(b *testing.B) {
	const blockSize = 64
	contract := storage.Address{19: 201}
	transactions := runtimeStorageTransactions(blockSize, contract)
	code := runtimeStorageUpdateCode()

	for _, mode := range []struct {
		name    string
		workers int
		serial  bool
	}{
		{name: "serial", serial: true},
		{name: "blockstm-4-workers", workers: 4},
	} {
		b.Run(mode.name, func(b *testing.B) {
			b.ReportAllocs()
			var totalReexecutions uint64
			for iteration := 0; iteration < b.N; iteration++ {
				state := storage.NewMemoryState()
				if err := state.SetCode(contract, code); err != nil {
					b.Fatal(err)
				}

				if mode.serial {
					for txIndex, transaction := range transactions {
						if _, err := core.ProcessTransaction(state, transaction); err != nil {
							b.Fatalf("serial transaction %d: %v", txIndex, err)
						}
					}
					continue
				}

				result, err := ExecuteBlock(state, transactions, mode.workers)
				if err != nil {
					b.Fatalf("execute block: %v", err)
				}
				for _, count := range result.Reexecutions {
					totalReexecutions += count
				}
			}
			if !mode.serial && totalReexecutions == 0 {
				b.Fatal("runtime-selected storage slot workload produced no re-executions")
			}
			if !mode.serial {
				b.ReportMetric(float64(totalReexecutions)/float64(b.N), "reexec/block")
			}
		})
	}
}

func runtimeStorageTransactions(blockSize int, contract storage.Address) []core.Transaction {
	transactions := make([]core.Transaction, blockSize)
	for index := range transactions {
		// Different transactions share runtime-selected slots, while their
		// senders remain independent so storage conflicts are what force retries.
		slot := byte((index/4)%4 + 1)
		input := make([]byte, 32)
		input[31] = slot
		target := contract
		transactions[index] = core.Transaction{
			From:     storage.Address{18: 0xA0, 19: byte(index + 1)},
			To:       &target,
			GasLimit: 30_000,
			Data:     input,
		}
	}
	return transactions
}

func runtimeStorageUpdateCode() []byte {
	return []byte{
		opcodes.OpPush1, 0,
		opcodes.OpCallDataLoad,
		opcodes.OpDup1,
		opcodes.OpSload,
		opcodes.OpPush1, 1,
		opcodes.OpAdd,
		opcodes.OpSwap1,
		opcodes.OpSstore,
	}
}

// BenchmarkExecuteBlockZeroConflictStorage isolates the Block-STM overhead on
// a fixed 64-transaction workload. Each transaction has an independent sender
// and selects a distinct storage slot at runtime, so all writes are disjoint.
func BenchmarkExecuteBlockZeroConflictStorage(b *testing.B) {
	const blockSize = 64
	contract := storage.Address{19: 202}
	transactions := zeroConflictStorageTransactions(blockSize, contract)
	code := runtimeStorageUpdateCode()

	for _, mode := range []struct {
		name    string
		workers int
		serial  bool
	}{
		{name: "serial", serial: true},
		{name: "serial-mode", serial: true, workers: -1},
		{name: "parallel-1", workers: 1},
		{name: "parallel-4", workers: 4},
	} {
		b.Run(mode.name, func(b *testing.B) {
			b.ReportAllocs()
			runTransactions := append([]core.Transaction(nil), transactions...)
			b.StopTimer()
			state := seedStorageBenchmarkState(b, contract, code, 0, runTransactions)
			b.ResetTimer()
			b.StartTimer()
			var totalReexecutions uint64
			for iteration := 0; iteration < b.N; iteration++ {
				switch {
				case mode.workers == -1:
					result, err := ExecuteBlockWithMode(state, runTransactions, ModeSerial, 1)
					if err != nil {
						b.Fatalf("serial-mode block: %v", err)
					}
					if len(result.Conflicts) != 0 {
						b.Fatalf("serial-mode workload unexpectedly reported %d conflicts", len(result.Conflicts))
					}
				case mode.serial:
					for index, transaction := range runTransactions {
						if _, err := core.ProcessTransaction(state, transaction); err != nil {
							b.Fatalf("serial transaction %d: %v", index, err)
						}
					}
				default:
					result, err := ExecuteBlock(state, runTransactions, mode.workers)
					if err != nil {
						b.Fatalf("parallel block with %d workers: %v", mode.workers, err)
					}
					if len(result.Conflicts) != 0 {
						b.Fatalf("parallel workload unexpectedly reported %d conflicts", len(result.Conflicts))
					}
					for _, count := range result.Reexecutions {
						totalReexecutions += count
					}
				}
				for index := range runTransactions {
					runTransactions[index].Nonce++
				}
			}
			if mode.workers > 0 {
				b.ReportMetric(float64(totalReexecutions)/float64(b.N), "reexec/block")
			}
		})
	}
}

// BenchmarkExecuteBlockZeroConflictStateSetup measures the baseline cost of
// creating and seeding the zero-conflict fixture without executing a block.
func BenchmarkExecuteBlockZeroConflictStateSetup(b *testing.B) {
	const blockSize = 64
	contract := storage.Address{19: 202}
	transactions := zeroConflictStorageTransactions(blockSize, contract)
	code := runtimeStorageUpdateCode()
	b.ReportAllocs()
	for iteration := 0; iteration < b.N; iteration++ {
		_ = seedStorageBenchmarkState(b, contract, code, 0, transactions)
	}
}

// BenchmarkExecuteBlockZeroConflictStateSize keeps the block fixed while
// growing unrelated storage. State construction is outside the timed region,
// so ns/op reflects execution against the different total state sizes.
func BenchmarkExecuteBlockZeroConflictStateSize(b *testing.B) {
	const blockSize = 64
	contract := storage.Address{19: 202}
	transactions := zeroConflictStorageTransactions(blockSize, contract)
	code := runtimeStorageUpdateCode()

	for _, unrelatedEntries := range []int{0, 1_000, 10_000, 100_000} {
		for _, mode := range []struct {
			name    string
			workers int
			serial  bool
		}{
			{name: "serial", serial: true},
			{name: "parallel-1", workers: 1},
			{name: "parallel-4", workers: 4},
		} {
			b.Run(fmt.Sprintf("entries=%d/%s", unrelatedEntries, mode.name), func(b *testing.B) {
				b.ReportAllocs()
				runTransactions := append([]core.Transaction(nil), transactions...)
				b.StopTimer()
				state := seedStorageBenchmarkState(b, contract, code, unrelatedEntries, runTransactions)
				b.ResetTimer()
				b.StartTimer()
				for iteration := 0; iteration < b.N; iteration++ {
					if mode.serial {
						for index, transaction := range runTransactions {
							if _, err := core.ProcessTransaction(state, transaction); err != nil {
								b.Fatalf("serial transaction %d: %v", index, err)
							}
						}
					} else if result, err := ExecuteBlock(state, runTransactions, mode.workers); err != nil {
						b.Fatalf("parallel block with %d workers: %v", mode.workers, err)
					} else if len(result.Conflicts) != 0 {
						b.Fatalf("parallel workload unexpectedly reported %d conflicts", len(result.Conflicts))
					}
					for index := range runTransactions {
						runTransactions[index].Nonce++
					}
				}
			})
		}
	}
}

func zeroConflictStorageTransactions(blockSize int, contract storage.Address) []core.Transaction {
	transactions := make([]core.Transaction, blockSize)
	for index := range transactions {
		slot := index + 1
		input := make([]byte, 32)
		input[30] = byte(slot >> 8)
		input[31] = byte(slot)
		target := contract
		transactions[index] = core.Transaction{
			From:     storage.Address{17: 0xC0, 18: byte(index >> 8), 19: byte(index + 1)},
			To:       &target,
			GasLimit: 30_000,
			Data:     input,
		}
	}
	return transactions
}

func seedStorageBenchmarkState(
	b *testing.B,
	contract storage.Address,
	code []byte,
	unrelatedEntries int,
	transactions []core.Transaction,
) *storage.MemoryState {
	b.Helper()
	state := storage.NewMemoryState()
	if err := state.SetCode(contract, code); err != nil {
		b.Fatal(err)
	}
	for _, transaction := range transactions {
		if err := state.SetBalance(transaction.From, storage.Word{31: 1}); err != nil {
			b.Fatal(err)
		}
	}
	unrelatedAddress := storage.Address{19: 203}
	for index := 0; index < unrelatedEntries; index++ {
		var key storage.Word
		key[28] = byte(index >> 24)
		key[29] = byte(index >> 16)
		key[30] = byte(index >> 8)
		key[31] = byte(index)
		if err := state.SetStorage(unrelatedAddress, key, storage.Word{31: 1}); err != nil {
			b.Fatal(err)
		}
	}
	return state
}

package blockstm

import (
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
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

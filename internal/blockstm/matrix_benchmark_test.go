package blockstm

import (
	"fmt"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

// BenchmarkBlockSizeMatrix measures one block per operation. Fixture creation
// and state seeding are deliberately outside the timed region.
func BenchmarkBlockSizeMatrix(b *testing.B) {
	for _, workload := range []string{"light-storage", "light-transfers", "heavy-compute"} {
		for _, conflictPercent := range []int{0, 25} {
			for _, blockSize := range []int{64, 256, 1_000, 5_000} {
				for _, mode := range []struct {
					name    string
					workers int
				}{
					{name: "serial"},
					{name: "parallel-4", workers: 4},
					{name: "parallel-8", workers: 8},
				} {
					name := fmt.Sprintf("%s/conflicts=%02d/block=%04d/%s", workload, conflictPercent, blockSize, mode.name)
					b.Run(name, func(b *testing.B) {
						benchmarkBlockSizeCase(b, workload, conflictPercent, blockSize, mode.workers)
					})
				}
			}
		}
	}
}

func benchmarkBlockSizeCase(b *testing.B, workload string, conflictPercent, blockSize, workers int) {
	const contractByte = byte(0xE1)
	contract := storage.Address{19: contractByte}
	var code []byte
	if workload == "light-storage" {
		code = matrixStorageCode()
	} else if workload == "heavy-compute" {
		code = append(keccakLoopCode(64), matrixStorageCode()...)
	}
	transactions := matrixTransactions(workload, conflictPercent, blockSize, contract)
	b.ReportAllocs()
	b.ReportMetric(float64(blockSize), "tx/block")
	var totalReexecutions uint64
	var totalConflicts uint64

	for iteration := 0; iteration < b.N; iteration++ {
		b.StopTimer()
		state := storage.NewMemoryState()
		if len(code) > 0 {
			if err := state.SetCode(contract, code); err != nil {
				b.Fatal(err)
			}
		}
		for _, transaction := range transactions {
			if err := state.SetBalance(transaction.From, storage.Word{31: 2}); err != nil {
				b.Fatal(err)
			}
		}
		b.StartTimer()

		if workers == 0 {
			for index, transaction := range transactions {
				if _, err := core.ProcessTransaction(state, transaction); err != nil {
					b.Fatalf("serial transaction %d: %v", index, err)
				}
			}
		} else {
			result, err := ExecuteBlock(state, transactions, workers)
			if err != nil {
				b.Fatalf("ExecuteBlock with %d workers: %v", workers, err)
			}
			for _, count := range result.Reexecutions {
				totalReexecutions += count
			}
			totalConflicts += uint64(len(result.Conflicts))
		}
	}
	if workers > 0 {
		b.ReportMetric(float64(totalReexecutions)/float64(b.N), "reexec/block")
		b.ReportMetric(float64(totalConflicts)/float64(b.N), "conflicts/block")
	}
}

func matrixTransactions(workload string, conflictPercent, blockSize int, contract storage.Address) []core.Transaction {
	transactions := make([]core.Transaction, blockSize)
	sharedCount := blockSize * conflictPercent / 100
	sharedRecipient := storage.Address{17: 0xC2, 18: 0xFF, 19: 0x01}

	for index := range transactions {
		sender := matrixAddress(0xA1, index+1)
		nonce := uint64(0)
		var target *storage.Address
		var data []byte
		value := storage.Word{}
		gasLimit := uint64(30_000)

		switch workload {
		case "light-storage":
			to := contract
			target = &to
			data = make([]byte, 32)
			data = matrixSlotData(index, sharedCount)
		case "light-transfers":
			to := matrixAddress(0xB1, index+1)
			if index < sharedCount {
				to = sharedRecipient
			}
			target = &to
			value[31] = 1
		case "heavy-compute":
			to := contract
			target = &to
			gasLimit = 1_000_000
			data = matrixSlotData(index, sharedCount)
		default:
			panic("unknown matrix workload: " + workload)
		}

		transactions[index] = core.Transaction{
			From:     sender,
			To:       target,
			Nonce:    nonce,
			Value:    value,
			GasLimit: gasLimit,
			Data:     data,
		}
	}
	return transactions
}

func matrixAddress(prefix byte, index int) storage.Address {
	var address storage.Address
	address[16] = prefix
	address[17] = byte(index >> 16)
	address[18] = byte(index >> 8)
	address[19] = byte(index)
	return address
}

func matrixSlotData(index, sharedCount int) []byte {
	data := make([]byte, 32)
	slot := index + 1
	if index < sharedCount {
		slot = 1
	}
	data[28] = byte(slot >> 24)
	data[29] = byte(slot >> 16)
	data[30] = byte(slot >> 8)
	data[31] = byte(slot)
	return data
}

func matrixStorageCode() []byte {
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

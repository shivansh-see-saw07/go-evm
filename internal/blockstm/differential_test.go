package blockstm

import (
	"bytes"
	"math/rand"
	"reflect"
	"strconv"
	"testing"

	"github.com/shivansh-see-saw07/go-evm/internal/core"
	"github.com/shivansh-see-saw07/go-evm/internal/opcodes"
	"github.com/shivansh-see-saw07/go-evm/internal/storage"
)

type differentialStorageKey struct {
	address storage.Address
	slot    storage.Word
}

type differentialCase struct {
	name         string
	transactions []core.Transaction
	addresses    []storage.Address
	storageKeys  []differentialStorageKey
	setup        func(*storage.MemoryState) error
}

func FuzzExecuteBlockMatchesSerialExecution(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7})
	f.Add([]byte{255, 0, 0, 255, 1, 1, 0, 3, 2, 2, 1, 0})

	f.Fuzz(func(t *testing.T, entropy []byte) {
		const senderCount = 4
		const accountCount = 8
		blockSize := 8
		if len(entropy) > 0 {
			blockSize += int(entropy[0] % 25)
		}

		accounts := make([]storage.Address, accountCount)
		for index := range accounts {
			accounts[index] = storage.Address{18: 0xf0, 19: byte(index + 1)}
		}
		nonces := make([]uint64, senderCount)
		transactions := make([]core.Transaction, blockSize)
		for index := range transactions {
			selector := func(offset int) byte {
				if len(entropy) == 0 {
					return byte(index*31 + offset*17)
				}
				return entropy[(index*3+offset)%len(entropy)]
			}
			senderIndex := int(selector(0)) % senderCount
			recipientIndex := senderCount + int(selector(1))%(accountCount-senderCount)
			recipient := accounts[recipientIndex]
			transactions[index] = core.Transaction{
				From:     accounts[senderIndex],
				To:       &recipient,
				Nonce:    nonces[senderIndex],
				Value:    storage.Word{31: selector(2)%3 + 1},
				GasLimit: 30_000,
			}
			nonces[senderIndex]++
		}

		serialState := storage.NewMemoryState()
		for _, address := range accounts[:senderCount] {
			if err := serialState.SetBalance(address, storage.Word{30: 0xff, 31: 0xff}); err != nil {
				t.Fatalf("initialize serial balance: %v", err)
			}
		}
		serialResults := make([]*core.ExecutionResult, len(transactions))
		for index, transaction := range transactions {
			result, err := core.ProcessTransaction(serialState, transaction)
			if err != nil {
				t.Fatalf("serial transaction %d: %v", index, err)
			}
			serialResults[index] = result
		}

		for _, workers := range []int{1, 2, 4, 8} {
			parallelState := storage.NewMemoryState()
			for _, address := range accounts[:senderCount] {
				if err := parallelState.SetBalance(address, storage.Word{30: 0xff, 31: 0xff}); err != nil {
					t.Fatalf("initialize Block-STM balance: %v", err)
				}
			}
			result, err := ExecuteBlock(parallelState, transactions, workers)
			if err != nil {
				t.Fatalf("ExecuteBlock with %d workers: %v", workers, err)
			}
			if !reflect.DeepEqual(result.Transactions, serialResults) {
				t.Fatalf("transaction results differ from serial execution with %d workers", workers)
			}
			assertDifferentialStateEqual(t, serialState, parallelState, accounts, nil)
		}

		secondTransactions := append([]core.Transaction(nil), transactions...)
		nonceOffsets := make(map[storage.Address]uint64, senderCount)
		for _, transaction := range transactions {
			nonceOffsets[transaction.From]++
		}
		for index := range secondTransactions {
			secondTransactions[index].Nonce += nonceOffsets[secondTransactions[index].From]
		}
		autoSerialState := storage.NewMemoryState()
		for _, address := range accounts[:senderCount] {
			if err := autoSerialState.SetBalance(address, storage.Word{30: 0xff, 31: 0xff}); err != nil {
				t.Fatalf("initialize two-block serial balance: %v", err)
			}
		}
		var secondSerialResults []*core.ExecutionResult
		for index, transaction := range append(append([]core.Transaction(nil), transactions...), secondTransactions...) {
			result, err := core.ProcessTransaction(autoSerialState, transaction)
			if err != nil {
				t.Fatalf("two-block serial transaction %d: %v", index, err)
			}
			if index >= len(transactions) {
				secondSerialResults = append(secondSerialResults, result)
			}
		}
		for _, policy := range []GearPolicy{RetryBasedPolicy, TimingBasedPolicy, PredictPolicy} {
			autoState := storage.NewMemoryState()
			for _, address := range accounts[:senderCount] {
				if err := autoState.SetBalance(address, storage.Word{30: 0xff, 31: 0xff}); err != nil {
					t.Fatalf("initialize %v auto balance: %v", policy, err)
				}
			}
			config := DefaultGearConfig()
			config.Policy = policy
			config.Workers = 4
			config.MinTransactions = 1
			config.MinExpectedWork = 0
			config.SerialRetryThreshold = 0.30
			config.ParallelRetryThreshold = 0.10
			config.ProbeInterval = 1
			config.MaxProbeInterval = 512
			config.ProbeBackoff = ExponentialProbeBackoff
			config.TimingImprovement = 0.10
			config.TimingSmoothing = 0.25
			config.MaxTargetSamples = 64
			gear, err := NewGearStick(config, nil)
			if err != nil {
				t.Fatalf("create %v auto gear: %v", policy, err)
			}
			firstAuto, err := gear.ExecuteBlock(autoState, transactions)
			if err != nil {
				t.Fatalf("first %v auto block: %v", policy, err)
			}
			secondAuto, err := gear.ExecuteBlock(autoState, secondTransactions)
			if err != nil {
				t.Fatalf("second %v auto block: %v", policy, err)
			}
			if !reflect.DeepEqual(firstAuto.Transactions, serialResults) || !reflect.DeepEqual(secondAuto.Transactions, secondSerialResults) {
				t.Fatalf("%v auto results differ from two-block serial execution", policy)
			}
			assertDifferentialStateEqual(t, autoSerialState, autoState, accounts, nil)
		}
	})
}

func TestExecuteBlockReexecutesOnRuntimeSelectedStorageSlotConflicts(t *testing.T) {
	const blockSize = 32
	contract := storage.Address{19: 201}
	transactions := runtimeStorageTransactions(blockSize, contract)
	code := runtimeStorageUpdateCode()
	addresses := make([]storage.Address, 0, blockSize+1)
	storageKeys := make([]differentialStorageKey, 4)
	for index := range transactions {
		addresses = append(addresses, transactions[index].From)
	}
	addresses = append(addresses, contract)
	for index := range storageKeys {
		storageKeys[index] = differentialStorageKey{
			address: contract,
			slot:    storage.Word{31: byte(index + 1)},
		}
	}

	serialState := storage.NewMemoryState()
	if err := serialState.SetCode(contract, code); err != nil {
		t.Fatal(err)
	}
	serialResults := make([]*core.ExecutionResult, len(transactions))
	for index, transaction := range transactions {
		result, err := core.ProcessTransaction(serialState, transaction)
		if err != nil {
			t.Fatalf("serial transaction %d: %v", index, err)
		}
		serialResults[index] = result
	}

	parallelState := storage.NewMemoryState()
	if err := parallelState.SetCode(contract, code); err != nil {
		t.Fatal(err)
	}
	transactionOneAttempted := make(chan struct{})
	hooks := &executionHooks{
		beforeAttempt: func(index int) {
			if index == 0 {
				<-transactionOneAttempted
			}
		},
		afterAttempt: func(index int) {
			if index == 1 {
				close(transactionOneAttempted)
			}
		},
	}
	result, err := executeBlock(parallelState, transactions, 4, hooks)
	if err != nil {
		t.Fatalf("ExecuteBlock: %v", err)
	}
	totalReexecutions := uint64(0)
	for _, count := range result.Reexecutions {
		totalReexecutions += count
	}
	if totalReexecutions == 0 {
		t.Fatal("runtime-selected storage slot conflicts caused no re-executions")
	}
	if result.Reexecutions[1] == 0 {
		t.Fatalf("transaction 1 was not re-executed after transaction 0 published its slot: reexecutions=%v", result.Reexecutions)
	}
	for index := range serialResults {
		if !reflect.DeepEqual(result.Transactions[index], serialResults[index]) {
			t.Errorf("transaction %d result differs from serial execution", index)
		}
	}
	assertDifferentialStateEqual(t, serialState, parallelState, addresses, storageKeys)

	storageConflicts := 0
	for _, conflict := range result.Conflicts {
		if conflict.Access.Kind == storage.StorageAccess && conflict.ConflictPairs > 0 {
			storageConflicts++
		}
	}
	if storageConflicts == 0 {
		t.Fatal("runtime-selected storage slots were not reported as conflicting")
	}
}

func TestAutoGearMatchesSerialAcrossSerialAndParallelBlocks(t *testing.T) {
	testCase := independentTransferCase()
	secondBlock := append([]core.Transaction(nil), testCase.transactions...)
	for index := range secondBlock {
		secondBlock[index].Nonce++
	}

	serialState := storage.NewMemoryState()
	if err := testCase.setup(serialState); err != nil {
		t.Fatal(err)
	}
	for _, block := range [][]core.Transaction{testCase.transactions, secondBlock} {
		if _, err := ExecuteBlockWithMode(serialState, block, ModeSerial, 0); err != nil {
			t.Fatalf("serial reference block: %v", err)
		}
	}

	autoState := storage.NewMemoryState()
	if err := testCase.setup(autoState); err != nil {
		t.Fatal(err)
	}
	config := GearConfig{
		Workers:                4,
		MinTransactions:        1,
		MinExpectedWork:        0,
		SerialRetryThreshold:   0.30,
		ParallelRetryThreshold: 0.10,
		ProbeInterval:          1,
		MaxTargetSamples:       64,
	}
	gear, err := NewGearStick(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gear.ExecuteBlock(autoState, testCase.transactions); err != nil {
		t.Fatalf("first auto block: %v", err)
	}
	if _, err := gear.ExecuteBlock(autoState, secondBlock); err != nil {
		t.Fatalf("parallel-probe auto block: %v", err)
	}
	if gear.parallelBlocks != 1 {
		t.Fatalf("auto executed %d parallel blocks, want one probe after its serial startup block", gear.parallelBlocks)
	}
	assertDifferentialStateEqual(t, serialState, autoState, testCase.addresses, testCase.storageKeys)
}

func TestExecuteBlockMatchesSerialExecution(t *testing.T) {
	cases := []differentialCase{
		independentTransferCase(),
		interleavedSenderCase(),
		contractWriteAndRevertCase(),
		seededTransferCase(),
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			serialState := storage.NewMemoryState()
			if err := testCase.setup(serialState); err != nil {
				t.Fatalf("set up serial state: %v", err)
			}
			serialResults := make([]*core.ExecutionResult, len(testCase.transactions))
			for index, transaction := range testCase.transactions {
				result, err := core.ProcessTransaction(serialState, transaction)
				if err != nil {
					t.Fatalf("serial transaction %d: %v", index, err)
				}
				serialResults[index] = result
			}

			for _, workers := range []int{1, 2, 4, 8} {
				t.Run("workers="+strconv.Itoa(workers), func(t *testing.T) {
					parallelState := storage.NewMemoryState()
					if err := testCase.setup(parallelState); err != nil {
						t.Fatalf("set up Block-STM state: %v", err)
					}
					result, err := ExecuteBlock(parallelState, testCase.transactions, workers)
					if err != nil {
						t.Fatalf("ExecuteBlock with %d workers: %v", workers, err)
					}
					if len(result.Transactions) != len(serialResults) {
						t.Fatalf("result count = %d, want %d", len(result.Transactions), len(serialResults))
					}
					for index := range serialResults {
						if !reflect.DeepEqual(result.Transactions[index], serialResults[index]) {
							t.Errorf("transaction %d result differs from serial execution:\nBlock-STM: %#v\nserial:    %#v", index, result.Transactions[index], serialResults[index])
						}
					}
					assertDifferentialStateEqual(t, serialState, parallelState, testCase.addresses, testCase.storageKeys)
				})
			}
		})
	}
}

func independentTransferCase() differentialCase {
	transactions := make([]core.Transaction, 8)
	addresses := make([]storage.Address, 0, 16)
	senders := make([]storage.Address, 8)
	for i := range transactions {
		senders[i] = storage.Address{19: byte(i + 1)}
		recipient := storage.Address{18: 1, 19: byte(i + 1)}
		addresses = append(addresses, senders[i], recipient)
		transactions[i] = core.Transaction{
			From: senders[i], To: &recipient, Nonce: 0,
			Value: storage.Word{31: byte(i + 1)}, GasLimit: 30_000,
		}
	}
	setup := func(state *storage.MemoryState) error {
		for _, sender := range senders {
			if err := state.SetBalance(sender, storage.Word{31: 100}); err != nil {
				return err
			}
		}
		return nil
	}
	return differentialCase{name: "independent-transfers", transactions: transactions, addresses: addresses, setup: setup}
}

func interleavedSenderCase() differentialCase {
	senderA := storage.Address{19: 21}
	senderB := storage.Address{19: 22}
	senderC := storage.Address{19: 23}
	transactions := []core.Transaction{
		{From: senderA, To: &senderB, Nonce: 0, Value: storage.Word{31: 10}, GasLimit: 30_000},
		{From: senderB, To: &senderC, Nonce: 0, Value: storage.Word{31: 5}, GasLimit: 30_000},
		{From: senderA, To: &senderC, Nonce: 1, Value: storage.Word{31: 7}, GasLimit: 30_000},
		{From: senderB, To: &senderA, Nonce: 1, Value: storage.Word{31: 3}, GasLimit: 30_000},
		{From: senderC, To: &senderA, Nonce: 0, Value: storage.Word{31: 2}, GasLimit: 30_000},
	}
	addresses := []storage.Address{senderA, senderB, senderC}
	setup := func(state *storage.MemoryState) error {
		for _, address := range addresses {
			if err := state.SetBalance(address, storage.Word{30: 3, 31: 232}); err != nil {
				return err
			}
		}
		return nil
	}
	return differentialCase{name: "interleaved-senders", transactions: transactions, addresses: addresses, setup: setup}
}

func contractWriteAndRevertCase() differentialCase {
	senderA := storage.Address{19: 31}
	senderB := storage.Address{19: 32}
	senderC := storage.Address{19: 33}
	writeContract := storage.Address{19: 40}
	revertContract := storage.Address{19: 41}
	writeSlot := storage.Word{31: 1}
	revertSlot := storage.Word{31: 2}
	transactions := []core.Transaction{
		{From: senderA, To: &writeContract, Nonce: 0, GasLimit: 30_000},
		{From: senderB, To: &writeContract, Nonce: 0, GasLimit: 30_000},
		{From: senderC, To: &revertContract, Nonce: 0, GasLimit: 30_000},
	}
	addresses := []storage.Address{senderA, senderB, senderC, writeContract, revertContract}
	storageKeys := []differentialStorageKey{
		{address: writeContract, slot: writeSlot},
		{address: revertContract, slot: revertSlot},
	}
	setup := func(state *storage.MemoryState) error {
		for _, sender := range []storage.Address{senderA, senderB, senderC} {
			if err := state.SetBalance(sender, storage.Word{31: 100}); err != nil {
				return err
			}
		}
		if err := state.SetCode(writeContract, []byte{
			opcodes.OpPush1, 42,
			opcodes.OpPush1, 1,
			opcodes.OpSstore,
		}); err != nil {
			return err
		}
		return state.SetCode(revertContract, []byte{
			opcodes.OpPush1, 99,
			opcodes.OpPush1, 2,
			opcodes.OpSstore,
			opcodes.OpPush1, 0,
			opcodes.OpPush1, 0,
			opcodes.OpRevert,
		})
	}
	return differentialCase{
		name: "contract-writes-and-revert", transactions: transactions,
		addresses: addresses, storageKeys: storageKeys, setup: setup,
	}
}

func seededTransferCase() differentialCase {
	const senderCount = 4
	const accountCount = 8
	const transactionCount = 32
	accounts := make([]storage.Address, accountCount)
	for i := range accounts {
		accounts[i] = storage.Address{18: 1, 19: byte(i + 1)}
	}
	nonces := make([]uint64, senderCount)
	transactions := make([]core.Transaction, transactionCount)
	random := rand.New(rand.NewSource(14_2026))
	for index := range transactions {
		senderIndex := random.Intn(senderCount)
		recipientIndex := random.Intn(accountCount)
		if recipientIndex == senderIndex {
			recipientIndex = senderCount + random.Intn(accountCount-senderCount)
		}
		recipient := accounts[recipientIndex]
		transactions[index] = core.Transaction{
			From:     accounts[senderIndex],
			To:       &recipient,
			Nonce:    nonces[senderIndex],
			Value:    storage.Word{31: byte(random.Intn(10) + 1)},
			GasLimit: 30_000,
		}
		nonces[senderIndex]++
	}
	setup := func(state *storage.MemoryState) error {
		for _, address := range accounts[:senderCount] {
			if err := state.SetBalance(address, storage.Word{30: 39, 31: 16}); err != nil {
				return err
			}
		}
		return nil
	}
	return differentialCase{name: "seeded-mixed-transfers", transactions: transactions, addresses: accounts, setup: setup}
}

func assertDifferentialStateEqual(
	t *testing.T,
	serial, parallel storage.State,
	addresses []storage.Address,
	storageKeys []differentialStorageKey,
) {
	t.Helper()
	for _, address := range addresses {
		serialBalance, err := serial.GetBalance(address)
		if err != nil {
			t.Fatalf("read serial balance for %x: %v", address, err)
		}
		parallelBalance, err := parallel.GetBalance(address)
		if err != nil {
			t.Fatalf("read Block-STM balance for %x: %v", address, err)
		}
		if parallelBalance != serialBalance {
			t.Errorf("balance for %x = %x, serial wants %x", address, parallelBalance, serialBalance)
		}

		serialNonce, err := serial.GetNonce(address)
		if err != nil {
			t.Fatalf("read serial nonce for %x: %v", address, err)
		}
		parallelNonce, err := parallel.GetNonce(address)
		if err != nil {
			t.Fatalf("read Block-STM nonce for %x: %v", address, err)
		}
		if parallelNonce != serialNonce {
			t.Errorf("nonce for %x = %d, serial wants %d", address, parallelNonce, serialNonce)
		}

		serialCode, err := serial.GetCode(address)
		if err != nil {
			t.Fatalf("read serial code for %x: %v", address, err)
		}
		parallelCode, err := parallel.GetCode(address)
		if err != nil {
			t.Fatalf("read Block-STM code for %x: %v", address, err)
		}
		if !bytes.Equal(parallelCode, serialCode) {
			t.Errorf("code for %x = %x, serial wants %x", address, parallelCode, serialCode)
		}
	}
	for _, key := range storageKeys {
		serialValue, err := serial.GetStorage(key.address, key.slot)
		if err != nil {
			t.Fatalf("read serial storage for %x[%x]: %v", key.address, key.slot, err)
		}
		parallelValue, err := parallel.GetStorage(key.address, key.slot)
		if err != nil {
			t.Fatalf("read Block-STM storage for %x[%x]: %v", key.address, key.slot, err)
		}
		if parallelValue != serialValue {
			t.Errorf("storage %x[%x] = %x, serial wants %x", key.address, key.slot, parallelValue, serialValue)
		}
	}
}

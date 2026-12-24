# go-evm vs go-ethereum: KECCAK call benchmark

## Summary

This is an archival **direct-frame microbenchmark** of go-evm and official go-ethereum v1.16.9. It is not a gear-policy benchmark, full transaction/block-processor comparison, or Ethereum conformance result. It compares the same bytecode and call workload through go-evm's `core.RunWithState` and Geth's `vm.EVM.Run`; the current predict-versus-Geth batch results are documented in [`shanghai_gear_switch_report.md`](shanghai_gear_switch_report.md).

The harness now checks matching gas for its KECCAK loop workload, including the 3-gas expansion of fresh frame memory to 32 bytes. It also checks gas equality for MLOAD, MSTORE, CALLDATACOPY, and RETURN examples. This closes only the tested memory-accounting gaps; other opcode, storage, intrinsic-transaction, and fee semantics remain incomplete. Therefore, the timings are useful for comparing these two call paths on this workload, but must not be presented as a comparison of fully equivalent EVM semantics or as evidence that either implementation is generally faster.

## Environment

- go-ethereum: official release v1.16.9
- Go: go1.24.6 linux/amd64
- CPU: AMD Ryzen 7 5800H with Radeon Graphics
- Benchmark process: GOMAXPROCS=8 (reported by Go's benchmark suffix)
- GC: Go default; `GOGC` was not overridden
- Benchmark repetition: `-benchtime=100ms -count=10 -benchmem`
- Setup: bytecode, state databases, and transaction fixtures are created before the timer starts

The Geth dependency is in this nested module only. The project's root `go.mod` is not changed by the comparison harness.

## Workload and scope

The bytecode loops over KECCAK256 on a 32-byte memory range at offset zero. Cases use 8 or 64 loop iterations per call, and 64, 1,000, or 5,000 calls per benchmark operation (reported as calls/block for consistent workload units). Each call uses a 1,000,000 gas limit, empty input, zero call value, and the same target address and contract code. Calls are compute-only; the loop discards the digest. A separate test compares the returned 32-byte KECCAK digest against Geth.

The compared entry points are:

- go-evm: `core.RunWithState`, which runs a frame with fresh stack and memory.
- Geth: `vm.EVM.Run`, invoked on an EVM configured for the Shanghai context.

Both entry points run a frame directly, but they have different setup and state APIs, so this is a matched bytecode workload rather than an isolated opcode-dispatch comparison. Geth's frame runner is sequential and does not invoke its block processor. The separate go-evm serial/Block-STM table below is an internal comparison only; it is not a comparison of Block-STM against Geth.

## Direct-call results

Medians and variation are from `benchstat` over 10 samples. Time is normalized per call; B/op and allocs/op are per benchmark operation (the listed calls/operation). Gas is exact for this deterministic bytecode.

| KECCAK loops/call | Calls/operation | Time/call, go-evm / Geth | Gas/call, go-evm / Geth | B/op, go-evm / Geth | allocs/op, go-evm / Geth |
|---:|---:|---:|---:|---:|---:|
| 8 | 64 | 10.49 / 17.50 µs | 632 / 632 | 43.00 / 241.3 KiB | 704 / 1.537k |
| 8 | 1,000 | 10.65 / 17.35 µs | 632 / 632 | 671.9 KiB / 3.686 MiB | 11.00k / 24.02k |
| 8 | 5,000 | 10.59 / 17.09 µs | 632 / 632 | 3.281 / 18.47 MiB | 55.00k / 120.1k |
| 64 | 64 | 73.69 / 79.64 µs | 5,000 / 5,000 | 43.00 / 241.0 KiB | 704 / 1.538k |
| 64 | 1,000 | 73.49 / 79.31 µs | 5,000 / 5,000 | 671.9 KiB / 3.685 MiB | 11.00k / 24.03k |
| 64 | 5,000 | 73.55 / 77.06 µs | 5,000 / 5,000 | 3.281 / 18.39 MiB | 55.00k / 120.1k |

For this workload, the go-evm direct-frame path has lower measured time and allocations than Geth's direct-frame path. This is an observation about these APIs and this bytecode only. The tested gas matches, but wrapper costs differ and the implementations are not broadly gas-equivalent; it should not be generalized into a claim that go-evm's EVM is faster or more complete than Geth's.

## go-evm serial and Block-STM results

This is a separate comparison within go-evm. Each mode processes the same transactions and workload. Gas totals match between serial and parallel modes in all listed cases.

| KECCAK loops/transaction | Transactions/block | Serial transactions | Block-STM, 4 workers | Block-STM, 8 workers |
|---:|---:|---:|---:|---:|
| 8 | 64 | 714.5 µs | 1.063 ms | 1.160 ms |
| 8 | 1,000 | 11.36 ms | 14.63 ms | 14.91 ms |
| 8 | 5,000 | 58.01 ms | 66.56 ms | 69.13 ms |
| 64 | 64 | 4.818 ms | 2.140 ms | 1.908 ms |
| 64 | 1,000 | 74.62 ms | 29.50 ms | 25.33 ms |
| 64 | 5,000 | 376.9 ms | 155.6 ms | 117.1 ms |

Serial wins for the light workload. For 64-loop compute-heavy transactions, Block-STM is faster in every tested block size; at 5,000 transactions, 8 workers take 117.1 ms versus 376.9 ms for serial. These figures describe go-evm's own execution modes and do not compare Block-STM with Geth's block processor.

## Correctness checks and known gap

The comparison module tests:

- matching KECCAK output bytes for a 32-byte digest;
- exact gas equality for KECCAK loop counts 1, 8, 64, and 255;
- exact gas equality for representative MLOAD, MSTORE, CALLDATACOPY, and RETURN cases.

The gas tests require exact equality for the tested memory opcodes and KECCAK loops. They cover the tested opcode base costs, KECCAK/copy word costs, and frame memory expansion; they do not establish gas equivalence for CALL/CREATE, storage opcodes, other unimplemented opcodes, or transaction processing.

Passing this focused comparison does not establish full EVM compatibility. A stronger conformance claim requires matching gas and state behavior across the chosen fork's official execution fixtures and broader differential tests.

## Reproduction

From the repository root:

```sh
cd benchmarks/gethcompare
go test ./... -count=1
go test -run '^$' -bench '^BenchmarkKECCAKLoop$' -benchtime=100ms -count=10 -benchmem > bench_matched_geth_calls.txt
benchstat bench_matched_geth_calls.txt
go test -run '^$' -bench '^BenchmarkGoEVMBlockModes$' -benchtime=100ms -count=10 -benchmem > bench_goevm_modes.txt
benchstat bench_goevm_modes.txt
```

## Artifacts and validation

- `compare_test.go`: isolated Geth comparison and benchmarks
- `go.mod`, `go.sum`: isolated module pinned to Geth v1.16.9
- `bench_matched_geth_calls.txt`: raw direct-call benchmark samples
- `bench_goevm_modes.txt`: raw go-evm serial/Block-STM samples
- Validation run: comparison-module `go test ./... -count=1`, comparison-module `go vet ./...`, and repository-root `go test ./...` all passed.

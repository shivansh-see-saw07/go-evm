# go-evm vs go-ethereum: KECCAK call benchmark

## Summary

This is a reproducible **call-workload microbenchmark** of go-evm and the official go-ethereum EVM. It is not a full transaction-processor or block-processor comparison, and it is not an Ethereum conformance result. The harness compares the same bytecode and call workload through go-evm's `core.RunWithState` and Geth v1.16.9's `runtime.Call`.

A known gas mismatch remains: Geth charges 3 additional gas per call for expanding fresh EVM memory to 32 bytes; go-evm currently does not charge that memory-expansion cost. The benchmark reports the differing gas totals rather than adjusting them. Therefore, the timings are useful for comparing these two call paths on this workload, but must not be presented as a comparison of fully equivalent EVM semantics or as evidence that either implementation is generally faster.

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
- Geth: `core/vm/runtime.Call`, which invokes Geth's EVM through its public call helper and returns remaining gas.

These are the closest usable public entry points for this harness, but they are not identical wrappers: `runtime.Call` includes Geth call/EVM setup and state-database access, while `RunWithState` is a lower-level frame API. The time and allocation results therefore include differing API/setup costs; they do not isolate opcode dispatch alone.

Geth's `runtime.Call` is an EVM call, not Geth's transaction pool or block processor. Separately, go-evm's `ProcessTransaction` explicitly omits intrinsic transaction gas and fee processing. For that reason, no Geth transaction-pipeline result is included, and the go-evm Block-STM results below are compared only with go-evm serial transaction execution.

## Direct-call results

Medians and variation are from `benchstat` over 10 samples. Time and allocation figures are normalized per call from the benchmark's calls-per-operation. Gas is exact for this deterministic bytecode.

| KECCAK loops/call | Calls/operation | Time/call, go-evm / Geth | Gas/call, go-evm / Geth | B/op, go-evm / Geth | allocs/op, go-evm / Geth |
|---:|---:|---:|---:|---:|---:|
| 8 | 64 | 10.32 / 17.76 µs | 629 / 632 | 41.00 / 241.3 KiB | 640 / 1.537k |
| 8 | 1,000 | 10.52 / 17.57 µs | 629 / 632 | 640.6 KiB / 3.686 MiB | 10.00k / 24.02k |
| 8 | 5,000 | 10.43 / 17.13 µs | 629 / 632 | 3.128 / 18.47 MiB | 50.00k / 120.1k |
| 64 | 64 | 74.03 / 81.76 µs | 4,997 / 5,000 | 41.00 / 241.3 KiB | 640 / 1.538k |
| 64 | 1,000 | 74.72 / 79.49 µs | 4,997 / 5,000 | 640.6 KiB / 3.686 MiB | 10.00k / 24.03k |
| 64 | 5,000 | 74.40 / 79.06 µs | 4,997 / 5,000 | 3.128 / 18.39 MiB | 50.00k / 120.1k |

For this workload, the go-evm frame path has lower measured time and allocations than Geth's public `runtime.Call` path. This is an observation about these APIs and this bytecode only. Because the wrapper costs differ and gas semantics are not yet identical, it should not be generalized into a claim that go-evm's EVM is faster or more complete than Geth's.

## go-evm serial and Block-STM results

This is a separate comparison within go-evm. Each mode processes the same transactions and workload. Gas totals match between serial and parallel modes in all listed cases.

| KECCAK loops/transaction | Transactions/block | Serial transactions | Block-STM, 4 workers | Block-STM, 8 workers |
|---:|---:|---:|---:|---:|
| 8 | 64 | 0.705 ms | 1.062 ms | 1.197 ms |
| 8 | 1,000 | 11.33 ms | 15.00 ms | 16.15 ms |
| 8 | 5,000 | 56.38 ms | 69.57 ms | 75.63 ms |
| 64 | 64 | 4.756 ms | 2.210 ms | 2.181 ms |
| 64 | 1,000 | 74.91 ms | 30.35 ms | 25.19 ms |
| 64 | 5,000 | 373.4 ms | 152.6 ms | 115.6 ms |

Serial wins for the light workload. For 64-loop compute-heavy transactions, Block-STM is faster in every tested block size; at 5,000 transactions, 8 workers take 115.6 ms versus 373.4 ms for serial. These figures describe go-evm's own execution modes and do not compare Block-STM with Geth's block processor.

## Correctness checks and known gap

The comparison module tests:

- matching KECCAK output bytes for a 32-byte digest;
- the deterministic gas difference for loop counts 1, 8, 64, and 255.

The latter test records the known +3 gas/call difference instead of requiring gas equality. This difference is a real EVM-semantics gap in go-evm's current memory-expansion accounting; it has not been fixed as part of this benchmark work.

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

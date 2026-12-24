# Shanghai KECCAK workload: parallel go-evm vs Geth

## Result in brief

On this compute-heavy, independent-call workload, go-evm's Block-STM execution
used its parallel path and beat both go-evm serial block execution and Geth's
sequential direct-frame baseline. With 8 workers, the measured block time was
2.17 ms for 64 calls, 26.0 ms for 1,000 calls, and 108.9 ms for 5,000 calls.
That is a useful demonstration of go-evm's parallel-execution advantage on this
workload; it is not a general claim that go-evm is faster than Geth.

## Setup and comparability

- Geth is pinned to mainnet Shanghai activation context: block 17,034,870,
  timestamp 1,681,338,455. go-evm has no fork selector, so only the exercised
  opcode subset is compared.
- Both execute identical KECCAK-loop bytecode: 64 KECCAK iterations per call,
  32-byte memory input at offset zero, empty calldata, zero value, and
  1,000,000 gas per call. The harness checks that per-call and total block gas
  match exactly.
- Each block has 64, 1,000, or 5,000 transactions/calls. Each transaction has
  its own sender; calls run the same code and do not write contract storage, so
  this is a compute-heavy, largely independent workload.
- Contract/state setup and 10 warm-up blocks are outside the timed region.
  There are 10 benchmark samples (`-benchtime=100ms -count=10 -benchmem`), on
  Linux/amd64, Go 1.24.6, Ryzen 7 5800H, GOMAXPROCS=8, default GC.
- go-evm's measured paths include transaction and block-execution machinery:
  serial transactions, Block-STM with 4 or 8 workers, and predict auto.
  Geth is measured by running the same frames sequentially through `vm.EVM.Run`.
  That is not a Geth transaction/block processor, so this is a matched workload
  and gas comparison, not a full client-pipeline apples-to-apples benchmark.

## Median time per block

Medians and spread are from `benchstat`; percentages compare the displayed
medians. Negative Geth distance means go-evm took less time than the sequential
Geth frame baseline. Predict distance is relative to the faster fixed go-evm
mode (8 workers here).

| Calls/block | go-evm serial | Block-STM 4 workers | Block-STM 8 workers | Predict auto | Geth sequential `EVM.Run` | 4-worker speedup vs serial | 8-worker speedup vs serial | Predict vs faster fixed | 8-worker vs Geth |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 64 | 5.522 ms ±3% | 2.407 ms ±2% | 2.169 ms ±11% | 2.484 ms ±3% | 4.788 ms ±4% | 2.29× | 2.55× | +14.5% | -54.7% |
| 1,000 | 84.27 ms ±2% | 35.13 ms ±4% | 25.99 ms ±3% | 34.18 ms ±3% | 72.00 ms ±2% | 2.40× | 3.24× | +31.5% | -63.9% |
| 5,000 | 426.3 ms ±1% | 160.2 ms ±4% | 108.9 ms ±5% | 161.4 ms ±27% | 378.0 ms ±13% | 2.66× | 3.91× | +48.2% | -71.2% |

At 4 workers, the speedups over go-evm serial are 2.29×, 2.40×, and 2.66×
for 64, 1,000, and 5,000 calls. At 8 workers they are 2.55×, 3.24×, and
3.91×. Predict chose parallel for the timed blocks, but it was slower than the
fixed 8-worker mode by 14.5% to 48.2% in these measurements; its 5,000-call
measurement also had substantial variation. The predictor is therefore not
matching the fastest fixed worker configuration here.

The same gas totals were reported for every mode: 320,000 gas/block at 64
calls, 5,000,000 at 1,000 calls, and 25,000,000 at 5,000 calls (5,000 gas per
call). The 8-worker path was faster than Geth's sequential frame baseline by
54.7%, 63.9%, and 71.2%, respectively, in this narrow workload.

## Predict-mode verification

Predict received 10 untimed warm-up blocks per benchmark case. Its recorded
warm-up metrics show 6 serial blocks followed by 4 parallel blocks. I also ran
the benchmark's diagnostic replay for the same warm-up and timed-block count;
all replayed timed blocks selected `parallel`, with the reason
`predicted parallel time clears the 10% margin`. The replay output is in
[`predict_timed_mode_check.txt`](predict_timed_mode_check.txt).

## Files and reproduction

- Benchmark implementation: [`compare_test.go`](compare_test.go)
- Raw 10-sample output: [`shanghai_parallel_bench.txt`](shanghai_parallel_bench.txt)
- `benchstat` output: [`shanghai_parallel_benchstat.txt`](shanghai_parallel_benchstat.txt)
- Predict timed-mode check: [`predict_timed_mode_check.txt`](predict_timed_mode_check.txt)

From this directory:

```sh
go test -run '^$' -bench '^BenchmarkGearVersusGethCallBatches/work=064' -benchtime=100ms -count=10 -benchmem > shanghai_parallel_bench.txt
benchstat shanghai_parallel_bench.txt > shanghai_parallel_benchstat.txt
go test -run '^$' -bench '^BenchmarkGearVersusGethCallBatches/work=064/tx=(0064|1000|5000)/auto-predict$' -benchtime=100ms -count=1 -v > predict_timed_mode_check.txt
go test ./...
go test -race ./...
go vet ./...
```

Validation in `benchmarks/gethcompare`: `go test ./...`, `go test -race ./...`,
and `go vet ./...` passed after the benchmark changes.

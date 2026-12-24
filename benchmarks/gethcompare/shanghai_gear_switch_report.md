# Predict gear: Shanghai light-to-heavy comparison

## Bottom line

This experiment shows the intended gear behavior on the tested workload: predict
stays serial for light KECCAK calls and switches to Block-STM for heavier,
independent calls. On the 64-loop benchmark, fixed parallel go-evm is substantially
faster than go-evm serial and Geth's sequential-frame baseline. Predict is faster
than that Geth baseline in the heavy cases, but it trails fixed 8-worker Block-STM
by 17–40%.

So this is promising evidence for a narrow compute-heavy workload, not a win in
all situations and not proof that go-evm generally beats Geth. On light work,
serial go-evm is around Geth's sequential frame time, while predict's planning
adds roughly 4–6% over the faster fixed go-evm mode. The Geth side is not a full
transaction or block processor.

## Shanghai workload and method

- Geth v1.16.9 uses mainnet Shanghai context (block 17,034,870,
  timestamp 1,681,338,455). go-evm does not have fork selection; only the tested
  opcode behavior is compared.
- Both execute the same KECCAK-loop bytecode, with empty calldata, zero value,
  and a 1,000,000 gas limit per call. The harness checks equal gas totals.
  The bytecode performs 8 or 64 KECCAK iterations over 32 bytes at memory offset
  zero.
- Cases have 64, 1,000, or 5,000 calls per block. Senders are distinct and the
  calls do not write contract storage, making these independent compute calls.
- Setup and ten predictor warm-up blocks are outside the timed region. The full
  matrix has 10 samples per case, `-benchtime=100ms -benchmem`, Linux/amd64,
  Go 1.24.6, Ryzen 7 5800H, GOMAXPROCS=8, default GC.
- go-evm serial and Block-STM modes execute transactions/blocks. Geth runs the
  same number of frames sequentially via `vm.EVM.Run`. Geth is therefore a
  sequential EVM-frame baseline, not an equivalent Geth transaction processor.
  go-evm's block path includes transaction/block machinery that Geth's frame
  loop does not. The result is a matched bytecode-and-gas workload, not a full
  pipeline apples-to-apples comparison.

## Full-matrix median times

Times are `benchstat` medians in milliseconds per block; ranges are the
benchstat variation. “Auto vs best fixed” compares predict with the fastest of
serial, 4-worker, and 8-worker go-evm for that row. Negative “vs Geth” means
less elapsed time than the sequential Geth frame baseline.

| KECCAK loops/call | Calls/block | go-evm serial | Block-STM 4 workers | Block-STM 8 workers | Predict auto | Geth sequential frames | Auto vs best fixed | Auto vs Geth |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 8 | 64 | 0.777 ±2% | 1.101 ±6% | 1.183 ±8% | 0.821 ±2% | 0.774 ±2% | +5.8% | +6.1% |
| 8 | 1,000 | 12.16 ±2% | 14.93 ±5% | 15.13 ±5% | 12.68 ±1% | 11.99 ±5% | +4.3% | +5.8% |
| 8 | 5,000 | 63.02 ±1% | 61.53 ±5% | 65.71 ±6% | 64.04 ±3% | 60.26 ±1% | +4.1% | +6.3% |
| 64 | 64 | 5.455 ±1% | 2.418 ±2% | 2.101 ±8% | 2.455 ±2% | 4.761 ±2% | +16.8% | -48.4% |
| 64 | 1,000 | 84.25 ±1% | 33.84 ±4% | 26.56 ±5% | 34.62 ±5% | 71.24 ±1% | +30.3% | -51.4% |
| 64 | 5,000 | 440.4 ±4% | 161.7 ±4% | 116.2 ±4% | 162.2 ±14% | 361.6 ±3% | +39.6% | -55.1% |

For light calls, predict stayed serial. Serial was the best fixed mode at 64
and 1,000 calls; at 5,000 calls, 4 workers had the lowest median, although the
spread overlaps and the advantage is small. Predict remains within 5.8% of the
best fixed mode in all three light cases, but is 5.8–6.3% slower than Geth's
frame baseline by median.

For 64-loop calls, 8 workers was the fastest fixed mode in all three block
sizes. It was 2.60×, 3.17×, and 3.79× faster than go-evm serial, respectively.
Predict chose parallel but remained 16.8%, 30.3%, and 39.6% slower than fixed
8-worker execution. The fixed 8-worker path was 55.9%, 62.7%, and 67.9% faster
than Geth's sequential-frame baseline; predict was 48.4%, 51.4%, and 55.1%
faster than that baseline.

## Did predict make the switch?

Yes, for these stable benchmark cases:

- In the full matrix, the default predictor selected no parallel warm-up blocks
  for 8-loop calls, and its post-run probe stayed serial. Its diagnostic replay
  selected serial for all timed blocks at all three block sizes.
- For 64-loop calls, it selected parallel in four of the ten warm-up blocks
  after six serial training blocks. Its post-run probe selected parallel, and
  diagnostic replay selected parallel for every timed block at each size.
- A new same-gear regression test changes code at the same contract address
  after 8-loop calls, then executes 255-loop calls. On the normal test run, its
  trace is 10 serial light blocks, followed by six serial heavy learning blocks
  and four parallel heavy blocks. It checks gas for every block against the
  exact per-call gas measured in Geth's Shanghai-configured EVM frame.
- The decision is sensitive to measured work: under `-race`, the same test
  records 6 serial then 4 parallel decisions for the 8-loop workload, because
  race instrumentation changes the observed execution timings. Heavy calls
  still switch from six serial learning blocks to four parallel blocks. This
  is not a production benchmark, but it demonstrates that timing-trained
  selection can change when instrumentation/runtime costs alter its samples.

The normal and race traces are in
[`predict_switch_decisions.txt`](predict_switch_decisions.txt) and
[`predict_switch_race_decisions.txt`](predict_switch_race_decisions.txt);
the timed-block mode replay is in
[`shanghai_predict_mode_check.txt`](shanghai_predict_mode_check.txt).

## Allocation trade-off

`B/op` and `allocs/op` are per benchmark operation (one block-sized batch), not
per call. Representative predict versus Geth allocation results:

| Loops/call | Calls/block | Predict B/op / allocs/op | Geth B/op / allocs/op |
|---:|---:|---:|---:|
| 8 | 64 | 57.56 KiB / 870 | 98.14 KiB / 832 |
| 8 | 1,000 | 892.6 KiB / 13.34k | 1.498 MiB / 13.01k |
| 8 | 5,000 | 4.420 MiB / 66.60k | 7.491 MiB / 65.04k |
| 64 | 64 | 403.9 KiB / 3.188k | 98.16 KiB / 832 |
| 64 | 1,000 | 6.301 MiB / 49.38k | 1.497 MiB / 13.01k |
| 64 | 5,000 | 30.57 MiB / 247.1k | 7.489 MiB / 65.03k |

When predict selects parallel, Block-STM allocates considerably more than the
serial path. The throughput benefit on heavy compute comes with higher memory
and allocation pressure; this matrix does not measure long-running GC or
production block-size distributions.

## Decision

The data supports this limited claim: predict distinguishes the tested light
and heavy call types after training, and parallel execution gives a large
throughput improvement on independent KECCAK-heavy blocks. It does **not** show
that go-evm is better in all situations. Light blocks do not beat the Geth frame
baseline by time, predict adds overhead there, and predict is materially slower
than fixed 8-worker Block-STM on heavy blocks.

Most importantly, this is not a full Shanghai EVM conformance or client
comparison. go-evm lacks a fork selector and broader Shanghai behavior is not
covered; Geth's timed path is sequential direct frames, not Geth's transaction
or block processor. A claim of winning against Geth generally would require
matching transaction validity, intrinsic gas, state transitions, receipts,
block context, fork rules, and execution pipeline on both sides.

## Artifacts and validation

- [`compare_test.go`](compare_test.go): benchmark harness and light-to-heavy test
- [`shanghai_full_matrix_bench.txt`](shanghai_full_matrix_bench.txt): raw 10-sample matrix
- [`shanghai_full_matrix_benchstat.txt`](shanghai_full_matrix_benchstat.txt): benchstat summary
- [`predict_switch_decisions.txt`](predict_switch_decisions.txt): same-gear transition decisions
- [`shanghai_predict_mode_check.txt`](shanghai_predict_mode_check.txt): replayed timed-block decisions

Validation in this comparison module passed after the final edits:
`go test ./...`, `go test -race ./...`, and `go vet ./...`.

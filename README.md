# go-evm

A learning-oriented Go EVM with serial execution and an experimental Block-STM executor.

## What wins where

- **Parallel Block-STM** can win on sufficiently compute-heavy transactions with independent state access. The internal KECCAK benchmark shows a large fixed-parallel advantage once the predictor has learned the call and slot pattern.
- **Serial** usually wins for light transfers and lightly contended storage: scheduler, tracking, and prediction overhead can outweigh the transaction work. Shared-slot contention can make fixed parallel execution much slower because transactions need to be re-executed.
- **Predict auto** is now the default gear policy. It is a workload estimator, not a guarantee that the selected mode is fastest. In the measured mixed and heavy cases, predict still trails fixed parallel; changing workloads can make its slot history stale.

All numbers below are internal synthetic benchmarks and are machine- and workload-dependent. The checked-in outputs preserve raw samples and `benchstat` summaries; machine details and reproduction commands are included where recorded.

## Gear policies

The gear chooses a mode **once per block**; it does not change execution mode in the middle of a block. `DefaultGearConfig()` selects `PredictPolicy`. Retry-based and timing-based selection remain available by setting the policy explicitly; callers can also select serial or parallel directly for controlled execution and benchmarking.

- **Predict (default):** caches bounded per-call-type execution-work and written-slot history. It estimates the serial work and the parallel critical path plus configured per-transaction overhead. It selects parallel only when that estimate is at least 10% lower than serial. Unrecognized calls are treated as serial work. It samples calls over time and requires six learned phases by default before trusting slot history.
- **Retry-based:** gates parallel execution on minimum block size and expected work, then uses recent retry rate with hysteresis (30% to favor serial, 10% to favor parallel) and probes again after serial periods. It is retained for comparison, not used by default.
- **Timing-based:** tracks moving averages of nanoseconds per gas for serial and parallel execution, selecting parallel only when its estimate is at least 10% faster. It probes the other mode with exponential backoff. Timing history can lag after workload changes.

Predict and timing do not consistently meet the original goal of staying within 10% of the faster fixed mode. Predict can be worse during cold start, on mixed workloads, or after access patterns change. See the benchmark tables and the [detailed gear reports](gear-stage1-timing-report.md) for measured limitations.

## Predict gear vs Geth: matched KECCAK workload

This table reports **only go-evm predict mode and Geth**. The benchmark runs the same KECCAK bytecode, number of calls, gas limit, empty input, zero value, and initial contract code. It uses ten samples (`-benchtime=100ms -count=10 -benchmem`), ten untimed warm-up blocks, and setup outside the timer. Times are median **µs per block-sized batch**; the percentage is `(predict / Geth) - 1`, so a negative value means predict took less time.

| KECCAK loops/call | Calls/block | go-evm predict | Geth sequential `EVM.Run` | Predict vs Geth | Predict mode in timed blocks | Gas/block, both sides |
|---:|---:|---:|---:|---:|---|---:|
| 8 | 64 | 821.3 | 773.8 | +6.1% | Serial | 40,448 |
| 8 | 1,000 | 12,680 | 11,990 | +5.8% | Serial | 632,000 |
| 8 | 5,000 | 64,040 | 60,260 | +6.3% | Serial | 3,160,000 |
| 64 | 64 | 2,455 | 4,761 | -48.4% | Parallel | 320,000 |
| 64 | 1,000 | 34,620 | 71,240 | -51.4% | Parallel | 5,000,000 |
| 64 | 5,000 | 162,200 | 361,600 | -55.1% | Parallel | 25,000,000 |

For these workloads, predict stayed serial on light calls and selected parallel on heavy calls after learning. The timings show a useful heavy-compute result, but they are **not a strict apples-to-apples EVM or client comparison**: go-evm's predict path executes transactions and a block, while the Geth side runs direct frames sequentially. The benchmark measures the overhead and benefit of those respective paths, not identical APIs. Do not interpret the percentages as a general go-evm-vs-Geth performance claim.

Detailed methodology, limitations, raw samples, and `benchstat` output: [`benchmarks/gethcompare/shanghai_gear_switch_report.md`](benchmarks/gethcompare/shanghai_gear_switch_report.md). The raw full matrix is [`shanghai_full_matrix_bench.txt`](benchmarks/gethcompare/shanghai_full_matrix_bench.txt).

## Fresh predict shared-slot and slot-drift benchmarks

Rerun on the current tree with ten samples, `-benchtime=100ms`, and setup outside the timed region. Generalization cases each execute a sequence of eight 64-transaction blocks; the auto result uses the default six-phase learning floor. Times are **µs/block**, summarized by `benchstat`.

| Workload | Serial | Fixed 4 workers | Predict auto | Auto vs faster fixed | Parallel blocks/op (auto) |
|---|---:|---:|---:|---:|---:|
| Light | 104.4 | 1,267 | 116.3 | +11.5% | 0 / 8 |
| Heavy independent | 5,444 | 2,310 | 2,837 | +22.8% | 6.8 / 8 |
| Mixed | 2,797 | 1,801 | 2,008 | +11.5% | 7.14 / 8 |
| Alternating light/heavy | 2,822 | 1,822 | 1,509 | -17.2% | 3.33 / 8 |
| 25% shared slots | 153.9 | 1,462 | 191.3 | +24.3% | 0 / 8 |
| 50% shared slots | 153.8 | 1,789 | 187.0 | +21.6% | 0 / 8 |

A negative distance means auto's measured median was below the faster fixed median. Predict sensibly avoids parallel on these light shared-slot workloads, but its planning overhead still leaves it slower than the serial executor. On heavy and mixed cases, it selects parallel often yet does not fully recover the fixed-parallel performance. Alternating blocks happened to benefit from mixed-mode selection in this benchmark; do not generalize that result to arbitrary sequences.

The slot-drift benchmark trains on one slot pattern, then executes a 64-transaction target block with a different pattern. Training and fixture setup are outside the timer; the timed result includes target-block planning and execution.

| Slot-pattern change | Serial | Fixed 4 workers | Predict auto | Auto selected | Auto vs faster fixed | Fixed parallel retries/block |
|---|---:|---:|---:|---|---:|---:|
| Shared → independent | 21.15 ms | 7.064 ms | 22.11 ms | Serial | +213% | 0 |
| Independent → shared | 21.23 ms | 27.74 ms | 28.26 ms | Parallel | +33.1% | 58.9 |

These cases show the known history-staleness limitation: after training on shared slots, predict stays serial even though the target is independent; after training on independent slots, it selects parallel for newly contended work and pays for retries. This is why predict remains experimental.

Raw current-tree samples and the `benchstat` summary are in [`benchmarks/predict-policy/predict_default_shared_slot_drift.txt`](benchmarks/predict-policy/predict_default_shared_slot_drift.txt) and [`benchmarks/predict-policy/predict_default_shared_slot_drift_benchstat.txt`](benchmarks/predict-policy/predict_default_shared_slot_drift_benchstat.txt).

## A profiling-driven scaling fix

CPU profiling the 25%-shared-key light-storage workload showed that retries called `RemoveTransactionVersions`, which scanned every MV-store shard, key, and version each time. At 5,000 transactions this cleanup consumed about 80% of profiled CPU; the block had about 1,247 re-executions.

The store now indexes keys by transaction, including estimate markers. Retry cleanup visits only that transaction's keys and uses binary search to find its versions. Sorted-slice deletion can still shift versions on hot keys, but the broad store-wide scan is gone.

| Transactions/block | Before | After | Change |
|---:|---:|---:|---:|
| 64 | 1.699 ms | 1.286 ms | -24% |
| 1,000 | 59.92 ms | 24.87 ms | -58% |
| 5,000 | 1,074.2 ms | 123.7 ms | -88% |

These are internal 4-worker Block-STM benchmarks with 25% of transactions sharing a storage key, compared across ten samples. The index adds a small allocation cost (about 2–3% more bytes in these cases).

## Comparison scope and limits

The Geth version in this benchmark is official go-ethereum v1.16.9, configured for the mainnet Shanghai activation context (block 17,034,870; timestamp 1,681,338,455). The measured Geth baseline is **sequential direct `vm.EVM.Run` frames**; the benchmark does not invoke Geth's transaction or block processor. Geth v1.16.9's block processor also applies transactions in order ([source](https://github.com/ethereum/go-ethereum/blob/v1.16.9/core/state_processor.go)). Newer Geth source has a BAL-driven parallel block path that requires Amsterdam and a block access list, and uses `GOMAXPROCS` workers; that later-fork path is not active in this Shanghai comparison ([source](https://github.com/ethereum/go-ethereum/blob/v1.17.10/core/state_processor_parallel.go)).

The tested opcode subset has matching gas totals, including the tested KECCAK memory expansion. This does not establish full Shanghai gas or state equivalence. The benchmark does not cover full transaction validity, intrinsic gas, fees, receipts, all opcodes, state-heavy contracts, failure behavior across the full fork rules, or Geth's block pipeline. go-evm has no fork selector and is a partial EVM. Therefore, report only the workload results above, with their path mismatch stated; do not claim go-evm is generally faster than Geth.

The Geth comparison intentionally does not put go-evm's fixed 4/8-worker rows in the Geth table. Those are go-evm-only controls that help measure predict's internal decision quality; Geth v1.16.9's tested Shanghai frame path does not expose corresponding fixed worker settings.

## Limits

- This is a **partial EVM**, not a production-complete Ethereum client.
- Gear selection is experimental, once per block, and does not interrupt or switch a block already executing.
- Predictor decisions depend on learned call and slot histories; cold start and workload drift can make them substantially slower than the faster fixed mode.
- Internal synthetic benchmarks are not production traces or a substitute for fork-specific conformance testing.
- The reported Geth baseline is sequential direct `vm.EVM.Run` frames, not Geth's transaction or block pipeline. The workload and tested gas match, but the execution scopes do not; no claim is made that go-evm is faster than Geth in general.

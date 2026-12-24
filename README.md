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

## Predict policy: cold start and steady state

These matched synthetic call-batch runs use the same KECCAK bytecode and call workload across go-evm modes and Geth's `runtime.Call`. Times are **µs per block**; each operation is one block of the listed transaction count. Cold start uses three untimed warm-up blocks; steady state uses ten. The predictor used serial for timed 8-loop cases and parallel for timed 64-loop cases in the steady-state run. Cold-start 64-loop cases took longer to learn: only the 64-transaction case switched during its timed sample.

**Cold start: 3 untimed warm-up blocks**

| KECCAK loops/call | Tx/block | Serial | Block-STM, 4 workers | Retry gear | Predict gear | Geth `runtime.Call` | Faster fixed | Predict vs faster fixed | Predict timed mode |
|---:|---:|---:|---:|---:|---:|---:|---|---:|---|
| 8 | 64 | 888.5 | 1,475 | 807.9 | 846.7 | 1,134 | Serial | -4.7% | Serial |
| 8 | 1,000 | 12,660 | 14,980 | 15,010 | 13,090 | 17,270 | Serial | +3.4% | Serial |
| 8 | 5,000 | 63,030 | 61,400 | 62,350 | 64,490 | 94,770 | Block-STM | +5.0% | Serial |
| 64 | 64 | 5,604 | 2,503 | 2,761 | 3,007 | 5,700 | Block-STM | +20.1% | Serial, then parallel |
| 64 | 1,000 | 84,870 | 34,260 | 37,050 | 84,270 | 77,440 | Block-STM | +146.0% | Serial |
| 64 | 5,000 | 432,800 | 167,900 | 162,600 | 422,800 | 391,800 | Block-STM | +151.8% | Serial |

**Steady state: 10 untimed warm-up blocks**

| KECCAK loops/call | Tx/block | Serial | Block-STM, 4 workers | Retry gear | Predict gear | Geth `runtime.Call` | Faster fixed | Predict vs faster fixed | Predict timed mode |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|
| 8 | 64 | 835.2 | 1,228 | 814.8 | 842.9 | 1,276 | Serial | +0.9% | Serial |
| 8 | 1,000 | 12,270 | 14,710 | 14,510 | 12,840 | 17,390 | Serial | +4.6% | Serial |
| 8 | 5,000 | 63,290 | 62,650 | 62,350 | 63,940 | 86,100 | Block-STM | +2.1% | Serial |
| 64 | 64 | 5,438 | 2,445 | 2,497 | 2,528 | 5,063 | Block-STM | +3.4% | Parallel |
| 64 | 1,000 | 84,680 | 34,520 | 33,980 | 35,020 | 77,560 | Block-STM | +1.4% | Parallel |
| 64 | 5,000 | 446,000 | 174,000 | 174,600 | 163,200 | 385,700 | Block-STM | -6.2% | Parallel |

The nominal -6.2% at 64 loops / 5,000 transactions is within substantial fixed-parallel sample variation; it is not evidence that auto makes execution faster. Predict's per-block decision work and learning delay are included in its time. Geth here runs sequential `runtime.Call` calls; it is not Geth's transaction/block processor, so these rows are **not** a full EVM or client apples-to-apples result.

Details, reproduction commands, raw samples, and `benchstat` files: [`benchmarks/gethcompare/gear_predict_report.md`](benchmarks/gethcompare/gear_predict_report.md).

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

## Comparison with go-ethereum

A scoped synthetic call benchmark compares the same KECCAK bytecode, call counts, gas limit, input, value, and initial contract code using go-evm's `RunWithState` and official go-ethereum v1.16.9's `runtime.Call`. These are public API-path measurements, not a pure interpreter comparison: the wrappers do different setup work. The benchmark is not a full transaction- or block-processor comparison. go-evm's simplified transaction path omits intrinsic transaction gas and fee processing, so its serial and Block-STM block results must not be presented as a general speed comparison with Geth's transaction pipeline.

The comparison also found a gas-accounting mismatch: Geth charges 3 more gas per call for expanding fresh memory to 32 bytes; go-evm currently omits that charge. See the detailed report linked above for the exact results and caveats.

## Limits

- This is a **partial EVM**, not a production-complete Ethereum client.
- Gear selection is experimental, once per block, and does not interrupt or switch a block already executing.
- Predictor decisions depend on learned call and slot histories; cold start and workload drift can make them substantially slower than the faster fixed mode.
- Internal synthetic benchmarks are not production traces or a substitute for fork-specific conformance testing.
- The Geth comparison uses sequential `runtime.Call`, not Geth's transaction pipeline. No claim is made that go-evm is faster than Geth in general.

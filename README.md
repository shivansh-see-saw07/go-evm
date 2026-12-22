# go-evm

A learning-oriented Go EVM with serial execution and an experimental Block-STM executor.

## What wins where

- **Parallel Block-STM** wins on sufficiently compute-heavy, independent transactions. In the internal KECCAK workload, 4–8 workers beat serial from the smallest tested block (64 transactions) through 5,000.
- **Serial** wins on light transfers and light storage, even with zero conflicts, because parallel tracking and scheduling cost more than the work. Serial also wins on heavily contended storage; retries make parallel execution especially costly.
- These results are workload-specific: shared-key heavy compute can benefit from parallelism at smaller block sizes, then lose to serial as retries grow.

## The gear stick

The selector chooses a mode once per block; it does not switch execution mode partway through a block. The retry-based policy starts serial, requires enough transactions and estimated work (default gate: 50,000), then uses recent retry rate with hysteresis (30% to favor serial, 10% to favor parallel). It periodically probes parallel after a serial verdict.

An opt-in timing policy keeps an EWMA of nanoseconds per gas for each mode. It starts with serial, samples parallel, and selects parallel only when its estimate is at least 10% faster. It periodically probes the other mode, with exponential backoff in the timing-policy benchmarks.

The 10% target is **not met consistently**. Timing auto was 13.6% slower than serial mode on light transfers, 23.7% slower on contended storage, and 15.0% slower on alternating light/heavy blocks. Its timing history can lag after a workload change, and probes add cost. See [`gear-stage1-timing-report.md`](gear-stage1-timing-report.md) for the detailed policy comparison. Mid-block switching remains unimplemented.

## A profiling-driven scaling fix

CPU profiling the 25%-shared-key light-storage workload showed that retries called `RemoveTransactionVersions`, which scanned every MV-store shard, key, and version each time. At 5,000 transactions this cleanup consumed about 80% of profiled CPU; the block had about 1,247 re-executions.

The store now indexes keys by transaction, including estimate markers. Retry cleanup visits only that transaction's keys and uses binary search to find its versions. Sorted-slice deletion can still shift versions on hot keys, but the broad store-wide scan is gone.

| Transactions/block | Before | After | Change |
|---:|---:|---:|---:|
| 64 | 1.699 ms | 1.286 ms | −24% |
| 1,000 | 59.92 ms | 24.87 ms | −58% |
| 5,000 | 1,074.2 ms | 123.7 ms | −88% |

These are internal 4-worker Block-STM benchmarks with 25% of transactions sharing a storage key, compared across ten samples. The index adds a small allocation cost (about 2–3% more bytes in these cases).

## Comparison with go-ethereum

A scoped synthetic call benchmark now compares the same KECCAK bytecode, call counts, gas limit, input, value, and initial contract code using go-evm's `RunWithState` and official go-ethereum v1.16.9's `runtime.Call`. For 64-loop calls, the measured medians were about 74–75 µs/call for the go-evm frame path and 79–82 µs/call for Geth; for 8-loop calls, about 10.3–10.5 µs and 17.1–17.8 µs respectively. These are public API-path measurements, not a pure interpreter comparison: the wrappers do different setup work, so do not interpret them as a general claim that one EVM is faster.

The comparison found a gas-accounting mismatch: Geth charges 3 more gas per call for expanding fresh memory to 32 bytes; go-evm currently omits that charge. The call benchmark is not a transaction- or block-processor comparison. go-evm's simplified transaction path omits intrinsic transaction gas and fee processing, so its serial and Block-STM block results are reported separately rather than compared with Geth's transaction pipeline.

See [`benchmarks/gethcompare/REPORT.md`](benchmarks/gethcompare/REPORT.md) for methodology, limitations, commands, full tables, and raw results. The isolated harness and repeated samples are in [`benchmarks/gethcompare/`](benchmarks/gethcompare/).

## Limits

This is a **partial EVM**, not a production-complete Ethereum client. The Geth comparison is a targeted synthetic call benchmark, not a full conformance suite; behavior has not been validated against the complete fork-specific execution fixtures or production transaction traces. Treat performance claims as preliminary and workload-dependent.

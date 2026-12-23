# Predict-policy experiment

Branch: `feature/blockstm-predict-policy` (not merged).

## Design

`PredictPolicy` is an experimental third gear policy. The existing retry- and
 timing-based policies remain available. It keeps a bounded cache keyed by
`(code hash, four-byte calldata selector)`, with average serial execution time
and observed storage-slot writer frequencies. The cache is bounded by
`MaxPredictionEntries`; slot observations are bounded by
`MaxPredictedSlotsPerEntry`. An incomplete slot set is treated conservatively
as unknown.

For each block, the planner estimates serial work `W`, the longest observed
same-account or same-storage-slot chain `C`, and the number of transactions
`n`. Its parallel estimate is

```
max(ceil(W / workers), C) + PredictOverheadPerTx * n
```

Parallel is selected only when that estimate is at least 10% below `W`.
`SelectPredictMode` is pure and has table-driven tests. An uncached contract
call, precompile, or contract creation forces serial execution. Serial
execution profiles calls to train the cache. Empty-code recipients use a
separate plain-transfer average and avoid hashing and selector lookup.

## Overhead calibration

Environment: Linux/amd64, AMD Ryzen 7 5800H. Calibration was run separately
from the generalization workloads, with 10 samples per case:

```
go test ./internal/blockstm -run '^$' \
  -bench '^BenchmarkPredictOverheadCalibration$' \
  -benchmem -benchtime=100ms -count=10
```

`benchstat` medians for one light-transfer block:

| Transactions | Serial | Parallel, 4 workers | Parallel excess per tx |
|---:|---:|---:|---:|
| 16 | 41.43 us | 357.8 us | 19.77 us |
| 64 | 121.9 us | 1,165 us | 16.30 us |
| 256 | 458.8 us | 5,278 us | 18.83 us |
| 1,024 | 1,862 us | 21,860 us | 19.53 us |

Based on the observed 16–20 us/transaction excess, the default was set to
`PredictOverheadPerTx = 20_000` ns/transaction. It remains configurable; this
is a machine/workload calibration, not a portable constant. The excess
includes the Block-STM path's tracking, MV-store, scheduling, and validation
costs in this benchmark, not just scheduler overhead.

## Held-out generalization results

The following workloads were not used to tune the overhead. Each operation
runs eight blocks of 64 transactions. State construction and seeding are
outside the timer; the auto gear is retained across operations so it can learn.
Times below are `benchstat` median `ns/block` converted to microseconds. The
serial baseline is `ExecuteBlockWithMode(..., ModeSerial, ...)`; parallel is
`ExecuteBlock(..., 4)`. Regret is `(auto / faster of serial and parallel) - 1`;
negative means auto beat both fixed-mode baselines. Auto's
`parallel blocks/op` is included to show its choices over the eight-block
sequence.

| Workload | Serial | Parallel (4) | Auto predict | Faster fixed mode | Auto regret | Auto parallel blocks/op |
|---|---:|---:|---:|---|---:|---:|
| Light transfers | 102.3 us | 1,292 us | 118.8 us | Serial | +16.1% | 0.000 |
| Heavy independent | 4,620 us | 2,171 us | 2,241 us | Parallel | +3.2% | 7.833 |
| Mixed light/heavy | 2,505 us | 1,805 us | 1,878 us | Parallel | +4.0% | 7.857 |
| Alternating light/heavy | 2,527 us | 1,794 us | 1,212 us | Parallel | -32.4% | 3.917 |
| 25% shared slots | 154.4 us | 1,481 us | 188.1 us | Serial | +21.8% | 0.000 |
| 50% shared slots | 150.8 us | 1,866 us | 188.3 us | Serial | +24.9% | 0.000 |

The retry counters in the fixed parallel baselines were zero for light,
heavy, mixed, and alternating; the shared-slot cases reported about 10.79 and
26.98 re-executions/block at 25% and 50%, respectively. Predict mode selected
serial for both shared-slot workloads and for light transfers. It selected
parallel after learning for heavy and mixed workloads. On alternating blocks,
it selected parallel for the heavy half and outperformed either fixed mode.

### Decision cost

`BenchmarkPredictDecisionTime` warms the prediction cache before timing and
measures planning plus pure selection, not transaction execution or profile
updates. It runs eight decisions per benchmark operation; the custom
`ns/decision` metric is the per-block number below. Planning allocates nothing
in these warmed cases:

| Workload | Time per block decision | Allocations per decision |
|---|---:|---:|
| Light | 6.76 us | 0 |
| Heavy | 22.37 us | 0 |
| Mixed | 29.87 us | 0 |
| Alternating | 15.41 us | 0 |
| 25% shared slots | 10.70 us | 0 |
| 50% shared slots | 10.84 us | 0 |

The 6.76 us light decision is about 6.6% of its 102.3 us serial block, already
above the 5% target. End-to-end auto additionally profiles a sample of serial
transactions and records observed slots, so compare the full auto results too.

### Why the earlier 103–128 us numbers fell

The earlier `decision-time.txt` and current `decision-time-codeinfo-cache.txt`
use the same units. Each benchmark operation plans eight 64-transaction blocks;
`ns/op` is the cost of all eight decisions, and the custom `ns/decision` metric
divides by eight. The old 103–128 us values were real planner time, not a setup
cost or an eightfold unit conversion. The old planner allocated 600–752 objects
per benchmark operation (about 300–590 KiB); the current warmed planner reuses
its buffers and reports zero allocations.

`stages-*.txt` show the main reductions for a light 64-transaction block:

| Iteration | Planner time | What changed |
|---|---:|---|
| Initial baseline | 104.1 us | Original planner |
| Code-hash cache | 77.1 us | Avoid hashing/copying code for every transaction |
| Sampling | 74.9 us | Profile known call types periodically instead of every call |
| Early decision exit | 24.8 us | Skip the dependency-chain pass when it cannot change serial selection |
| Buffer/map reuse | 12.9 us | Reuse planner structures and remove per-transaction allocations |
| Precompile fast path | 5.70 us | Reject ordinary addresses before the longer precompile check |
| Current code-info reuse | 5.87 us | One lookup for repeated consecutive destinations; no light-case gain |

These are sequential, implementation-stage measurements, not gains from one
single change. The current full decision metric is 6.76 us for light and
10.70–10.84 us for shared-slot workloads. Heavy and mixed decisions take 22–30
us because their dependency planning does more work; they should not be
summarized as “6–15 us” across every workload.

## Profiling and the code-info cache

The stage benchmark builds and seeds state outside the timer, then reuses that
state under an outer snapshot/revert for each execution. This avoids repeatedly
allocating benchmark setup state in profiles. The `serial-execute` stage includes
normal serial EVM execution plus sampled timing and `TrackingState`; the paired
`serial-execute-untracked` stage disables that sampling to estimate the combined
tracking/timer premium. `profile-update` measures learning and slot-frequency
updates separately. All warmed planner and update stages report zero allocations.

`benchstat` before/after the per-block code-info reuse change (10 samples,
100 ms each):

| Stage | Before | After | Change |
|---|---:|---:|---:|
| Planner, light | 5.71 us | 5.87 us | +2.8% |
| Planner, 25% shared | 14.62 us | 10.31 us | -29.5% |
| Planner, 50% shared | 14.72 us | 10.10 us | -31.4% |
| Serial execute, light | 99.37 us | 99.97 us | not significant |
| Serial execute, 25% shared | 146.5 us | 151.8 us | +3.6% |
| Serial execute, 50% shared | 150.1 us | 152.5 us | not significant |
| Profile update, light | 0.233 us | 0.231 us | not significant |
| Profile update, 25% shared | 3.04 us | 3.19 us | +4.8% |
| Profile update, 50% shared | 3.05 us | 3.15 us | +3.5% |

The planner cache is intentionally allocation-free and remembers only the
previous destination during a block. It turns repeated consecutive
`GetCodeInfo` calls into one lookup (covered by a test). The 25% shared planner
CPU profile had `MemoryState.GetCodeInfo` at 2.21% flat before this change; it
falls to 0.4% cumulative afterward. The post-change planner profile is dominated
by `planPredictBlock`, byte/address comparisons and map lookups. MemoryState
hashes code when storing it, so the planner's fast path does not re-hash or copy
bytecode per transaction.

The execution profile for shared-slot calls is mostly the EVM itself: in the
25% profile `ProcessTransaction` was 66.2% cumulative, `runFrame` 44.3%, and
`SLOAD`/`SSTORE` 6.6%/10.9% cumulative. The untracked-vs-tracked benchmark
measured an additional 14.8 us at 25% and 17.3 us at 50% per 64-transaction
block. This combined delta includes sampled tracking and per-call timers; it is
not a pure timer-only measurement. Light transfers added about 0.62 us. The
separate profile-update stage allocates 0 B/op and 0 allocs/op; its cost comes
from counting and hashing observed slots (about 3.2 us on shared-slot blocks).
In the 25% and 50%
`alloc_objects` profiles, `core.runFrame` accounts for about 80% cumulatively,
`Stack.Push` about 20% flat, and each of `MemoryState.SetNonce` and
`MemoryState.SetStorage` about 6.7% flat. The sampled
execution allocation delta is also visible in the paired benchmark:

| Workload | Tracked execution | Untracked execution | Delta |
|---|---:|---:|---:|
| Light | 99.97 us, 50.7 KB, 590 allocs | 99.35 us, 50.7 KB, 590 allocs | +0.62 us |
| 25% shared | 151.8 us, 70.3 KB, 961 allocs | 137.0 us, 63.8 KB, 909 allocs | +14.8 us, +6.5 KB, +52 allocs |
| 50% shared | 152.5 us, 70.3 KB, 961 allocs | 135.2 us, 63.8 KB, 909 allocs | +17.3 us, +6.5 KB, +52 allocs |

Unprofiled end-to-end `benchstat` data after the code-info cache show auto at
118.8 us vs 102.3 us serial for light blocks (+16.1%), 188.1 us vs 154.4 us
for 25% shared slots (+21.8%), and 188.3 us vs 150.8 us for 50% shared slots
(+24.9%). The cache helps contended planner cost but does not get auto within
5% of serial. The heavy independent case is 3.2% slower than fixed parallel in
this run. Avoid interpreting cross-run shifts in absolute numbers as caused by
the cache alone; the directly paired stage comparison is the stronger evidence.

## Sampling-rate cost

`GearConfig.PredictSampleInterval` is exported and configurable; it controls
both timing samples and access/slot tracking in production. A call type's first
cold observation is sampled to seed the cache. After training, interval `N`
samples every Nth call. The benchmark uses a 64-transaction, 25%-shared-storage
block with a previously trained call type, so the counts are exact:

| Interval | Samples/block | Sampling share | None | Timing only | Tracking only | Both |
|---:|---:|---:|---:|---:|---:|---:|
| 1 | 64 | 100% | 142.2 us | 154.2 us (+12.0) | 316.8 us (+174.6) | 326.2 us (+184.0) |
| 4 | 16 | 25% | 140.5 us | 149.9 us (+9.4) | 193.6 us (+53.1) | 207.7 us (+67.2) |
| 16 | 4 | 6.25% | 139.2 us | 141.0 us (+1.8) | 155.7 us (+16.5) | 159.6 us (+20.4) |
| 64 | 1 | 1.56% | 138.3 us | 137.8 us (~0) | 142.8 us (+4.5) | 145.6 us (+7.3) |

Times are per block; parenthetical values are excess over that interval's
`none` case. Tracking dominates the sampling overhead. At intervals 1/4/16/64,
tracking adds approximately 832/208/52/13 allocations per block; timing-only
adds no allocations. “Timing only” and “tracking only” are benchmark controls
that split the costs; production deliberately samples both together. The
default interval 16 therefore observes four of 64 calls per warm block, plus
the forced cold observation during training.

## Slot-distribution drift

`BenchmarkPredictSlotDrift` trains on one 64-call slot distribution, then
executes the same call type with a changed distribution. State setup and the
training block are outside the timer. The benchmark uses 255 KECCAK iterations,
4 workers, the default 20 us/transaction parallel-overhead estimate, and samples
every call. Auto includes planning, execution, and profile update; the fixed
modes time execution only.

| Trained slots → target slots | Auto choice | Serial | Parallel (4) | Auto | Parallel retries/block | Cost of stale choice |
|---|---|---:|---:|---:|---:|---|
| Shared → independent | Serial | 18.79 ms | 5.86 ms | 19.00 ms | 0 | Auto is 224% slower than the faster fixed mode (+13.14 ms) |
| Independent → shared | Parallel | 18.69 ms | 22.64 ms | 24.21 ms | 56.1 | Auto is 29.5% slower than serial (+5.52 ms); parallel itself costs +3.95 ms |

Both transitions are wrong choices. A cached hot slot that becomes independent
keeps the estimated critical path high and suppresses parallelism. Conversely,
a newly hot slot absent from the cache is treated as independent; parallel
re-executes about 58.3 times per block in the auto run. The benchmark is a
controlled synthetic drift test, not a claim that all workload changes behave
this way.

## 500-block recovery after slot-distribution changes

The recovery test trains on one distribution, changes the target slots, then
runs 500 blocks at each sampling interval. “Correct” means selecting parallel
for independent slots and serial for a shared hot slot. Recovery is the first
block of a streak of 10 consecutive correct decisions; a first isolated correct
decision is not considered recovered. The 64-transaction fixture uses 255
KECCAK iterations per call and four workers.

The original cumulative slot-history trial kept adding observed slot counts:

| Sample interval | Change | First correct | First 10-correct streak | Correct decisions | Re-executions |
|---:|---|---:|---:|---:|---:|
| 16 | Shared → independent | 2 | 2 | 499/500 | 0 |
| 16 | Independent → shared | 1 | 3 | 499/500 | 40 |
| 64 | Shared → independent | 2 | Never | 5/500 | 0 |
| 64 | Independent → shared | 1 | 6 | 496/500 | 230 |

The latest-history trial clears a call type’s previous slot counts when new
samples for that call type are recorded in a block, while retaining the
cumulative execution-time average:

| Sample interval | Change | First correct | First 10-correct streak | Correct decisions | Re-executions |
|---:|---|---:|---:|---:|---:|
| 16 | Shared → independent | 2 | 2 | 499/500 | 0 |
| 16 | Independent → shared | 1 | 1 | 500/500 | 0 |
| 64 | Shared → independent | Never | Never | 0/500 | 0 |
| 64 | Independent → shared | 1 | 1 | 500/500 | 0 |

Replacing old slot history materially improves independent → shared recovery,
and interval 16 recovers quickly in both directions. It does not solve the
interval-64 shared → independent change: only one transaction is sampled per
64-call block, and the same transaction position is sampled repeatedly. In this
fixture that observation does not represent the block’s new independent-slot
distribution, so the predictor continues to choose serial. This is a sampling
aliasing limitation, not a change to the selection formula. No new policy or
threshold was added.

Raw 500-block outputs: `slot-recovery-cumulative.txt` and
`slot-recovery-latest.txt`.

## Assessment and limitations

The predictor chooses the broad gears correctly in this matrix, but it still
misses the 5% target when serial is faster: auto is 16.1% slower on light,
21.8% slower at 25% shared slots, and 24.9% slower at 50%. It is 3.2% and 4.0%
slower than fixed parallel on heavy and mixed, and beats both fixed baselines on
the alternating fixture. The latest code-info cache saves about 4.3–4.6 us of
shared-block planning; the remaining overhead comes mostly from sampled
tracking and the planner itself. Treat this as experimental, not an application
default, and do not infer production performance from internal synthetic
benchmarks.

## Reproducibility

Raw outputs are in this directory:

- `overhead-calibration.txt`
- `decision-time.txt`, `decision-time-codeinfo-cache.txt`
- `generalization-codeinfo-cache.txt`
- `sampling-costs.txt`, `slot-drift.txt`
- `stages-profile-fixed-before-cache.txt`
- `stages-profile-final.txt`
- `clean-light-execute-cpu.out`, `clean-light-execute-mem.out`
- `clean-25-plan-cpu.out`, `clean-25-execute-cpu.out`, `clean-25-execute-mem.out`
- `clean-50-plan-cpu.out`, `clean-50-execute-mem.out`
- `after-light-update-cpu.out`, `after-25-update-cpu.out`

The allocation profiles were recorded with `-memprofilerate=1` so attribution
is not dominated by sampling. That instrumentation dramatically slows the
benchmark; use the unprofiled repeated `benchstat` runs above for performance.

Summaries were produced with `benchstat` on those files. Commands:

```
go test ./internal/blockstm -run '^$' \
  -bench '^BenchmarkPredictGeneralization$' \
  -benchmem -benchtime=100ms -count=10

go test ./internal/blockstm -run '^$' \
  -bench '^BenchmarkPredictDecisionTime$' \
  -benchmem -benchtime=100ms -count=10

go test ./internal/blockstm -run '^$' \
  -bench '^BenchmarkPredictStageBreakdown$' \
  -benchmem -benchtime=100ms -count=10

go test ./internal/blockstm -run '^$' \
  -bench '^BenchmarkPredictSamplingCosts$' \
  -benchmem -benchtime=100ms -count=10

go test ./internal/blockstm -run '^$' \
  -bench '^BenchmarkPredictSlotDrift$' \
  -benchmem -benchtime=100ms -count=10
```

Validation on the latest slot-history changes:

- `go test ./...` — passed
- `go test -race ./...` — passed
- `go vet ./...` — passed
- Differential fuzzer: 10 minutes, 808,100 executions, 24 new interesting inputs (487 total corpus inputs); passed and includes `PredictPolicy`.
- Focused slot-history replacement test — passed

Raw recovery and fuzzer outputs are saved as `slot-recovery-latest.txt` and
`fuzz-10m-latest.txt`.

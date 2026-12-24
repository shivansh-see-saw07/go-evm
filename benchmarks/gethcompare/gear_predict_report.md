# Gear predict vs Geth call-batch benchmark

## Summary

The cold-start and steady-state runs use the same benchmark cases and default
predict policy. Cold-start has three untimed warm-up blocks (the existing
measurement); steady-state has ten untimed warm-up blocks. Each mode was rerun
alongside serial, fixed 4-worker Block-STM, retry gear, predict gear, and Geth
for 10 samples. No predictor rule or setting was changed.

The untimed decision replay confirms that predict ran **serial for every timed
8-loop case** and **parallel for every timed 64-loop case** in the steady-state
run. With ten warm-ups, heavy cases used serial for the first six warm-up
blocks while slot history was incomplete, then parallel for the remaining four
warm-ups and all timed blocks.

## Cold-start results: 3 untimed warm-up blocks

Medians from `benchstat`; times are µs/block. The signed predict distance is
`predict / faster fixed - 1`. Negative means a lower median than the faster
fixed mode, not necessarily a statistically significant improvement.

| KECCAK loops/call | Transactions/block | Serial | Block-STM, 4 workers | Retry gear | Predict gear | Geth `runtime.Call` | Faster fixed | Predict distance | Predict timed gear |
|---:|---:|---:|---:|---:|---:|---:|---|---:|---|
| 8 | 64 | 888.5 | 1,475 | 807.9 | 846.7 | 1,134 | Serial, 888.5 | -4.7% | Serial |
| 8 | 1,000 | 12,660 | 14,980 | 15,010 | 13,090 | 17,270 | Serial, 12,660 | +3.4% | Serial |
| 8 | 5,000 | 63,030 | 61,400 | 62,350 | 64,490 | 94,770 | Block-STM, 61,400 | +5.0% | Serial |
| 64 | 64 | 5,604 | 2,503 | 2,761 | 3,007 | 5,700 | Block-STM, 2,503 | +20.1% | Serial for first 3 timed blocks, then parallel |
| 64 | 1,000 | 84,870 | 34,260 | 37,050 | 84,270 | 77,440 | Block-STM, 34,260 | +146.0% | Serial |
| 64 | 5,000 | 432,800 | 167,900 | 162,600 | 422,800 | 391,800 | Block-STM, 167,900 | +151.8% | Serial |

## Steady-state results: 10 untimed warm-up blocks

| KECCAK loops/call | Transactions/block | Serial | Block-STM, 4 workers | Retry gear | Predict gear | Geth `runtime.Call` | Faster fixed | Predict distance | Predict timed gear |
|---:|---:|---:|---:|---:|---:|---:|---|---:|---|
| 8 | 64 | 835.2 | 1,228 | 814.8 | 842.9 | 1,276 | Serial, 835.2 | +0.9% | Serial |
| 8 | 1,000 | 12,270 | 14,710 | 14,510 | 12,840 | 17,390 | Serial, 12,270 | +4.6% | Serial |
| 8 | 5,000 | 63,290 | 62,650 | 62,350 | 63,940 | 86,100 | Block-STM, 62,650 | +2.1% | Serial |
| 64 | 64 | 5,438 | 2,445 | 2,497 | 2,528 | 5,063 | Block-STM, 2,445 | +3.4% | Parallel |
| 64 | 1,000 | 84,680 | 34,520 | 33,980 | 35,020 | 77,560 | Block-STM, 34,520 | +1.4% | Parallel |
| 64 | 5,000 | 446,000 | 174,000 | 174,600 | 163,200 | 385,700 | Block-STM, 174,000 | -6.2% | Parallel |

The 64-loop/5,000-transaction steady-state predict median is nominally below
fixed parallel, but fixed parallel's `benchstat` spread is ±21%; treat that
single comparison as noisy, not as evidence that predict itself makes execution
faster.

## Timed-mode confirmation and diagnosis

The benchmark turns decision logging off while timing. After timing, it replays
the same workload with the same number of blocks (`b.N`) and logs each warm-up
and timed-replay decision. These logs confirm all timed mode choices above.

- Light work (8 loops): all calls become known after six phases, but the
  configured 20µs-per-transaction overhead means the estimator does not clear
  the 10% margin; predict stays serial.
- Heavy work (64 loops), 10 warm-ups: phases 0–5 are serial while calls are
  unknown; after those phases complete, the remaining warm-ups and timed blocks
  choose parallel.
- Heavy work (64 loops), 3 warm-ups: 64 transactions has enough timed blocks to
  finish training and switches after its first three timed blocks. The 1,000-
  and 5,000-transaction samples have too few timed blocks at a 100ms benchmark
  target, so they remain serial for the timed sample. This is the cold-start
  learning delay, not a changed selector rule.

## Workload, scope, and reproduction

The bytecode repeatedly runs KECCAK256 over 32 bytes. Each call uses the same
code, destination, empty calldata, zero value, and 1,000,000 gas limit. Setup is
outside the timer; each benchmark operation is one block containing 64, 1,000,
or 5,000 transactions. Gas totals matched in all modes.

Geth's side is the same count of sequential `runtime.Call` invocations, not
Geth's transaction or block processor. go-evm's side includes block, gear, and
Block-STM machinery where selected. This is a matched EVM-call workload, not a
full-pipeline apples-to-apples comparison or a general performance claim.

From `benchmarks/gethcompare`:

```sh
go test -run '^$' -bench '^BenchmarkGearVersusGethCallBatches$' -benchtime=100ms -count=10 -benchmem -v > gear_predict_steady_comparison.txt
benchstat gear_predict_steady_comparison.txt > gear_predict_steady_benchstat.txt
```

Cold-start samples and their summary are retained in `gear_predict_comparison.txt`
and `gear_predict_benchstat.txt`. Steady-state samples and `benchstat` output
are in `gear_predict_steady_comparison.txt` and
`gear_predict_steady_benchstat.txt`. Per-block, untimed decision logs are
included in the steady-state raw output.

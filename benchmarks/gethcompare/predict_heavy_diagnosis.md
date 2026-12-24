# Predict-policy heavy-block diagnosis

The predict selector and defaults are unchanged. The cold-start behavior below
is from the retained three-warm-up run; the current benchmark uses ten warm-ups
and its steady-state results are in `gear_predict_report.md`.

## Cause and cold-start observations

With `PredictSampleInterval=16` and `PredictMinSlotPhases=6`, a call type remains
unknown until its slot history covers six distinct phases. `SelectPredictMode`
returns serial as soon as `UnknownCalls > 0`, before calculating an estimated
parallel time.

In the three-warm-up run, the 64-loop/64-transaction sample had enough timed
blocks to complete those phases. It remained serial for its first three timed
blocks, then selected parallel. The larger blocks took longer than the 100ms
benchmark target: the 1,000-transaction sample ran two timed blocks and the
5,000-transaction sample one. Including three warm-ups, they did not finish six
phases and stayed serial for that cold timed sample.

| Work | Transactions | Cold-start point | Known / unknown | Work (ns) | Chain (ns) | Overhead (ns) | Parallel estimate (ns) | Decision |
|---:|---:|---|---:|---:|---:|---:|---:|---|
| 64 loops | 64 | 3 warm-ups + first 3 timed blocks | 0 / 64 | 0 | 0 | 1,280,000 | 0* | Serial: unknown calls |
| 64 loops | 64 | After six phases complete | 64 / 0 | 5,499,648–6,135,104 | 85,932–95,861 | 1,280,000 | 2,654,912–2,813,776 | Parallel: clears 10% margin |
| 64 loops | 1,000 | 3 warm-ups + 2 timed blocks | 0 / 1,000 | 0 | 0 | 20,000,000 | 0* | Serial: unknown calls |
| 64 loops | 5,000 | 3 warm-ups + 1 timed block | 0 / 5,000 | 0 | 0 | 100,000,000 | 0* | Serial: unknown calls |

`*` The zero is the early-return estimate when calls are unknown. It does not
mean overhead is zero; overhead is logged separately.

## Steady-state confirmation

The current ten-warm-up benchmark logs every block in an untimed replay, using
the same number of timed blocks as the corresponding benchmark invocation.
For all three heavy block sizes, the first six warm-ups were serial with every
call unknown. Warm-up blocks 6–9 and every timed block selected parallel, with
all calls known. The 8-loop workloads remained serial in timed blocks because
their predicted parallel time did not clear the configured 10% margin.

The per-block logs are in `gear_predict_steady_comparison.txt`. The earlier
three-warm-up diagnostic snapshot is in `predict_heavy_diagnostics.txt`.

## Regression test

`TestPredictHeavyBlocksBecomeKnownAfterSixPhases` now asserts the current
behavior for 64, 1,000, and 5,000 transactions: serial with all calls unknown
before six completed phases, then parallel with all calls known. The test
passes; no rule or setting was changed.

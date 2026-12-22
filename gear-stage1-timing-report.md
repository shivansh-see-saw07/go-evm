# Stage 1 gear selector: timing policy comparison

## Scope and method

Stage 2 (switching in the middle of a block) remains deferred. This report compares the existing retry/gas selector (`auto-retry`) with an opt-in timing selector (`auto-timing`), using the same serial and 4-worker parallel implementations.

Benchmarks ran on the Ryzen 7 5800H, Linux/amd64, Go 1.24.6. Workload comparisons used ten samples at 100 ms per sample and `benchstat`; reported matrix numbers are median `ns/block`. Each matrix case runs 8 consecutive blocks. The runtime-storage matrix varies the fraction of transactions writing a shared, runtime-selected slot (0%, 25%, 50%) and block sizes 8, 32, and 64. The near-gate case estimates 50,091 gas/block. Auto benchmarks pass a nil logger.

## Timing policy

The existing retry selector remains available. The timing selector:

- Maintains an EWMA of wall-clock nanoseconds per gas for serial and parallel execution (smoothing factor 0.25).
- Chooses parallel only when its estimate is at least 10% faster than serial; otherwise it chooses serial.
- Starts with a serial baseline, then obtains a parallel sample. It probes the alternative mode at an 8-block interval, exponentially backing off to 512 after an unsuccessful probe and resetting when the preferred mode changes.
- Uses a 21,000-gas intrinsic baseline per successful transaction because this EVM's `GasUsed` reports execution gas and can be zero for EOA transfers. This permits meaningful timing samples for light-transfer blocks.

Selection is a pure function of supplied stats. Clock measurements occur outside that selector. The retry-based selector now defaults to serial after an initial parallel sample leaves its verdict unknown in the 10–30% deadband; it still performs the initial parallel sample after the serial baseline.

## Runtime-selected storage conflict matrix

`serial-mode` is the comparable serial baseline for auto modes because it uses the same block-level snapshot/result path. Times are `ns/block`.

| Shared-slot txs | Block | Serial mode | Parallel (4) | Auto retry | Auto timing |
|---:|---:|---:|---:|---:|---:|
| 0% | 8 | 177,900 | 2,048,000 | 2,072,000 | 199,000 |
| 25% | 8 | 178,200 | 2,036,000 | 2,087,000 | 193,300 |
| 50% | 8 | 177,900 | 2,048,000 | 369,300 | 195,400 |
| 0% | 32 | 710,000 | 5,375,000 | 5,580,000 | 789,900 |
| 25% | 32 | 699,800 | 5,914,000 | 5,904,000 | 780,800 |
| 50% | 32 | 713,300 | 7,260,000 | 781,500 | 782,800 |
| 0% | 64 | 1,467,000 | 10,250,000 | 10,200,000 | 1,652,000 |
| 25% | 64 | 1,427,000 | 12,320,000 | 1,523,000 | 1,645,000 |
| 50% | 64 | 1,420,000 | 15,770,000 | 1,582,000 | 1,715,000 |

Timing selection prevents the retry policy's severe regression on independent/light storage: the 0% and 25% cases no longer pay the sustained-parallel cost. Timing auto is 8–21% slower than serial-mode in this matrix, mostly due to periodic parallel probes; it is not yet within the desired 10% everywhere. It is within 10% in the three block-size-8 cases and in the 50%/32 case. The 50%/64 case remains about 21% slower than serial-mode.

The retry policy is up to roughly 12x slower than serial-mode for 0–25% shared-slot blocks of size 8, and roughly 8–9x slower for several size-32 cases. This confirms that a low retry count is not a reliable indicator of whether parallel execution pays off.

## Other workloads

Median `ns/block` from the same ten-sample benchmark run:

| Workload | Serial mode | Parallel (4) | Auto retry | Auto timing |
|---|---:|---:|---:|---:|
| Light independent transfers | 67,720 | 694,800 | 71,150 | 75,430 |
| Heavy independent compute | 2,426,000 | 1,162,000 | 1,179,000 | 1,207,000 |
| Hot sender | 30,680 | 295,900 | 31,340 | 32,750 |
| Contended storage | 176,800 | 2,301,000 | 189,500 | 208,300 |
| Alternating light/heavy blocks | 1,269,000 | 954,300 | 652,000 | 1,107,000 |
| Near 50,000-gas gate | 735,900 | 520,000 | 504,700 | 547,300 |

Timing auto avoids the large parallel regressions on hot sender and contended storage, but periodic probes make it slower than auto retry there. It also lags the retry selector substantially on alternating workloads: a single per-mode average is stale when the workload changes frequently. On heavy independent blocks timing auto is about 4% slower than the faster mode; near the gate it is about 5% slower than parallel.

For light transfers, timing auto records the 21,000 intrinsic baseline and stays close to serial mode. It does not treat zero execution gas as “no timing data.”

## Recovery after contention

After contended storage blocks, the timing selector returned to parallel after a median of 3 heavy independent blocks (2 serial heavy blocks plus the successful parallel probe; 9.88 ms median in this fixture, with high timing variance). The retry selector's prior recovery fixture required 8 serial blocks plus its successful probe with exponential 8→512 backoff, or 512 serial blocks plus the probe with fixed-512 probing.

The timing recovery result is fast, but should be read as a fixture-specific result: the recovery benchmark uses 32 independent transactions running a 64-iteration KECCAK loop, while the timing average has only one block per mode before the workload change.

## Validation

- `go test ./...`: passed.
- `go test -race ./...`: passed.
- `go vet ./...`: passed.
- `go test ./internal/blockstm -run '^$' -fuzz '^FuzzExecuteBlockMatchesSerialExecution$' -fuzztime=10m -parallel=4`: passed, 567,294 executions. The differential fuzzer compares both auto policies' transaction results and final state against serial execution.

Raw ten-sample benchmark output is in the local `gear-stage1-timing-bench.txt`; recovery output is in `gear-stage1-timing-recovery.txt`; fuzz output is in `gear-stage1-timing-fuzz.txt`. These generated logs are not included in the commit.

## Recommendation

Keep the timing policy as an opt-in alternative for further review. It is a much better decision signal for the storage conflict matrix, but its periodic-probe cost exceeds 10% on larger blocks and its single EWMA performs poorly on alternating workloads. Do not remove the retry policy yet, and do not start Stage 2. Next, evaluate probe interval/backoff cost and whether separate recent timing estimates by workload class can reduce staleness without adding excessive selector complexity.

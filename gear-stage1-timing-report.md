# Stage 1 gear selector: timing policy comparison

## Scope and method

Stage 2 (switching in the middle of a block) remains deferred. This report compares the existing retry/gas selector (`auto-retry`) with an opt-in timing selector (`auto-timing`), using the same serial and 4-worker parallel implementations.

Benchmarks ran on the Ryzen 7 5800H, Linux/amd64, Go 1.24.6. The corrected matrix, workload, and near-gate runs used ten samples at 100 ms per sample; tables report median `µs/block`. Every matrix operation executes 8 consecutive blocks, with the listed transaction count in each block. State creation and seeding are performed with the benchmark timer stopped for every operation. The runtime-storage matrix varies the fraction of transactions writing a shared, runtime-selected slot (0%, 25%, 50%) and block sizes 8, 32, and 64. The near-gate case estimates 50,091 gas/block. Auto benchmarks pass a nil logger.

## Timing policy

The existing retry selector remains available. The timing selector:

- Maintains an EWMA of wall-clock nanoseconds per gas for serial and parallel execution (smoothing factor 0.25).
- Chooses parallel only when its estimate is at least 10% faster than serial; otherwise it chooses serial.
- Starts with a serial baseline, then obtains a parallel sample. It probes the alternative mode at an 8-block interval, exponentially backing off to 512 after an unsuccessful probe and resetting when the preferred mode changes.
- Uses a 21,000-gas intrinsic baseline per successful transaction because this EVM's `GasUsed` reports execution gas and can be zero for EOA transfers. This permits meaningful timing samples for light-transfer blocks.

Selection is a pure function of supplied stats. Clock measurements occur outside that selector. The retry-based selector now defaults to serial after an initial parallel sample leaves its verdict unknown in the 10–30% deadband; it still performs the initial parallel sample after the serial baseline.

## Runtime-selected storage conflict matrix

Each `ns/op` from `go test` is for the full 8-block operation; the table below uses the benchmark's custom `ns/block` metric converted to microseconds. A row such as 25% / 64 means 64 transactions in each block, 8 blocks per operation, and 16 transactions per block selecting the same slot. `serial-mode` is the comparable serial baseline for auto modes because it uses the same block-level snapshot/result path.

The previous report's matrix values mistakenly used operation-scale `ns/op` while labeling them `ns/block`. For example, the saved raw serial sample was `1,476,093 ns/op` and `184,510 ns/block`: divide the operation time by 8. The earlier reported `1,427,000 ns/block` was therefore not the serial per-block time. The corrected table uses the `ns/block` metric and excludes fixture setup. The separate zero-conflict benchmark is one 64-transaction block with unique slots, not this 8-block, 25%-conflict workload.

| Shared-slot txs | Tx/block | Plain serial | Serial mode | Parallel (4) | Auto retry | Retry Δ vs plain / mode | Auto timing | Timing Δ vs plain / mode |
|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 0% | 8 | 21.108 | 20.895 | 250.349 | 253.370 | +1100.3% / +1112.6% | 23.367 | +10.7% / +11.8% |
| 25% | 8 | 20.519 | 20.462 | 252.041 | 254.697 | +1141.3% / +1144.7% | 22.927 | +11.7% / +12.0% |
| 50% | 8 | 20.230 | 20.796 | 258.274 | 42.642 | +110.8% / +105.0% | 22.625 | +11.8% / +8.8% |
| 0% | 32 | 79.151 | 78.603 | 615.918 | 653.221 | +725.3% / +731.0% | 84.908 | +7.3% / +8.0% |
| 25% | 32 | 80.293 | 77.789 | 712.165 | 696.016 | +766.8% / +794.7% | 88.201 | +9.8% / +13.4% |
| 50% | 32 | 79.748 | 76.596 | 862.845 | 85.475 | +7.2% / +11.6% | 85.954 | +7.8% / +12.2% |
| 0% | 64 | 161.570 | 164.401 | 1,192.658 | 1,290.302 | +698.6% / +684.8% | 180.010 | +11.4% / +9.5% |
| 25% | 64 | 165.184 | 159.298 | 1,513.824 | 171.250 | +3.7% / +7.5% | 181.589 | +9.9% / +14.0% |
| 50% | 64 | 162.226 | 155.414 | 1,965.120 | 171.726 | +5.9% / +10.5% | 185.201 | +14.2% / +19.2% |

All time columns are `µs/block`; deltas compare each auto policy against plain serial and serial mode respectively. On this corrected run, timing auto exceeds 10% versus serial mode in six of nine matrix cases, with the largest gap at 50% / 64 (+19.2%). Retry auto still selects a costly parallel gear on low-conflict small blocks: it is more than 7x slower than serial in the 0% and 25% size-32 cases and about 11x slower for size 8. The 25% / 64 retry-auto result is close to serial because this policy mostly stays serial there.

## Other workloads

Median `µs/block` from the corrected ten-sample runs:

| Workload | Plain serial | Serial mode | Parallel (4) | Auto retry | Auto timing |
|---|---:|---:|---:|---:|---:|
| Light independent transfers | 59.403 | 56.974 | 654.933 | 58.084 | 64.704 |
| Heavy independent compute | 2,413.816 | 2,404.164 | 1,119.106 | 1,154.091 | 1,178.189 |
| Hot sender | 29.577 | 29.225 | 293.493 | 29.974 | 32.224 |
| Contended storage | 156.816 | 152.106 | 2,284.818 | 169.173 | 188.130 |
| Alternating light/heavy blocks | 1,264.702 | 1,255.321 | 917.162 | 626.437 | 1,054.410 |
| Near 50,000-gas gate | 722.610 | 739.985 | 500.765 | 505.612 | 538.425 |

Timing auto is about 13.6% slower than serial mode on light transfers, 10.3% slower on hot sender, and 23.7% slower on contended storage. It remains within about 5.3% of the faster mode on heavy independent compute and 7.5% near the gate. It is about 15.0% slower than parallel on alternating light/heavy blocks; a single per-mode average is stale when the workload changes frequently. Retry auto remains close to the serial modes on light transfers and hot sender, but its matrix behavior still suffers when it selects sustained parallel execution for light blocks.

For light transfers, timing auto still records the 21,000 intrinsic baseline rather than treating zero execution gas as “no timing data.”

## Recovery after contention

After contended storage blocks, the timing selector returned to parallel after a median of 3 heavy independent blocks (2 serial heavy blocks plus the successful parallel probe; 9.88 ms median in this fixture, with high timing variance). The retry selector's prior recovery fixture required 8 serial blocks plus its successful probe with exponential 8→512 backoff, or 512 serial blocks plus the probe with fixed-512 probing.

The timing recovery result is fast, but should be read as a fixture-specific result: the recovery benchmark uses 32 independent transactions running a 64-iteration KECCAK loop, while the timing average has only one block per mode before the workload change.

## Validation

- `go test ./...`: passed.
- `go test -race ./...`: passed.
- `go vet ./...`: passed.
- `go test ./internal/blockstm -run '^$' -fuzz '^FuzzExecuteBlockMatchesSerialExecution$' -fuzztime=10m -parallel=4`: passed, 567,294 executions. The differential fuzzer compares both auto policies' transaction results and final state against serial execution.

Raw corrected ten-sample benchmark output is in local `gear-stage1-timing-matrix-setup-excluded.txt`, `gear-stage1-timing-workloads-setup-excluded.txt`, and `gear-stage1-timing-near-threshold-setup-excluded.txt`. The earlier `gear-stage1-timing-matrix-serialmode.txt` is retained as the pre-correction run and includes setup in its timed work. Recovery output is in `gear-stage1-timing-recovery.txt`; fuzz output is in `gear-stage1-timing-fuzz.txt`. Generated logs are not included in the commit.

## Recommendation

Keep the timing policy as an opt-in alternative for further review. It is a much better decision signal for the storage conflict matrix, but its periodic-probe cost exceeds 10% on larger blocks and its single EWMA performs poorly on alternating workloads. Do not remove the retry policy yet, and do not start Stage 2. Next, evaluate probe interval/backoff cost and whether separate recent timing estimates by workload class can reduce staleness without adding excessive selector complexity.

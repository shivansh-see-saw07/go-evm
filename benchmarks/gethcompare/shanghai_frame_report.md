# Shanghai EVM-frame comparison: go-evm vs Geth

## Fork and scope

The harness pins Geth to Ethereum mainnet's Shanghai activation point: block
17,034,870 and timestamp 1,681,338,455. The fork test verifies Shanghai is
active and Cancun is not. go-evm has no fork-selection configuration; this
comparison is limited to the tested opcode subset, whose costs and behavior
match at Shanghai. It is not evidence of full Shanghai conformance.

Both sides execute the same KECCAK-loop bytecode through direct frame APIs:
go-evm `core.RunWithState` and Geth `vm.EVM.Run`. Code/state setup is outside
the timed region. Each measured operation executes 64, 1,000, or 5,000 frames;
input and value are zero, gas limit is 1,000,000 per frame, and the contract
address and initial code match. The tested bytecode does not read block/transaction
context or access persistent state. Gas-per-block matched exactly in every
benchmark case.

The Geth EVM and contract frame are created per invocation (Geth documents that
an EVM should not be reused); go-evm creates a new frame context per invocation.
Thus this compares direct successful frame execution including each side's
per-frame setup, not an isolated opcode dispatch loop. Exceptional-failure
gas/revert behavior is tested separately through Geth's top-level `runtime.Call`
wrapper: raw `EVM.Run` itself leaves exceptional gas handling to its caller.

## Results

Ten samples, `-benchtime=100ms`, `-benchmem`; median and spread from `benchstat`.
Times are per block-sized batch of frames. Negative distance means go-evm was
faster; positive means go-evm was slower.

| KECCAK loops/frame | Frames/batch | go-evm | Geth | go-evm vs Geth | B/op (go-evm / Geth) |
|---:|---:|---:|---:|---:|---:|
| 8 | 64 | 757.3 µs | 781.6 µs | -3.1% | 43.00 / 98.13 KiB |
| 8 | 1,000 | 11.89 ms | 12.37 ms | -3.9% | 671.9 KiB / 1.497 MiB |
| 8 | 5,000 | 59.40 ms | 62.58 ms | -5.1% | 3.281 / 7.488 MiB |
| 64 | 64 | 5.443 ms | 4.780 ms | +13.9% | 43.00 / 98.12 KiB |
| 64 | 1,000 | 82.57 ms | 74.06 ms | +11.5% | 671.9 KiB / 1.499 MiB |
| 64 | 5,000 | 421.7 ms | 366.0 ms | +15.2% | 3.281 / 7.487 MiB |

The same gas totals were reported on both sides: 40,448 / 632,000 / 3,160,000
for 8-loop batches, and 320,000 / 5,000,000 / 25,000,000 for 64-loop batches.

## Correctness checks

The comparison module tests verify:

- Mainnet Shanghai is active and Cancun is inactive at the configured block/time.
- Exact gas usage for the KECCAK loop and MLOAD, MSTORE, CALLDATACOPY, and
  RETURN memory-expansion cases.
- Matching returned KECCAK digest and gas.
- An underflowing ADD fails on both sides, consumes all frame gas at the
  top-level call boundary, and leaves code/storage unchanged.

## Reproduction

From `benchmarks/gethcompare`:

```sh
go test ./...
go test -run '^$' -bench '^BenchmarkKECCAKLoop$' -benchtime=100ms -count=10 -benchmem > shanghai_frame_bench.txt
benchstat shanghai_frame_bench.txt > shanghai_frame_benchstat.txt
```

Raw samples are in [`shanghai_frame_bench.txt`](shanghai_frame_bench.txt);
`benchstat` output is in
[`shanghai_frame_benchstat.txt`](shanghai_frame_benchstat.txt).

## Limits

This is a narrow EVM-frame comparison, not a transaction or block-pipeline test.
The test bytecode uses a small subset of Shanghai EVM behavior; Go-evm does not
select a fork and does not implement the full Shanghai opcode set or all
fork-dependent state/gas rules. The storage-mutating opcodes are deliberately
not part of the timed workload because their full warm/cold and refund rules
are not yet modeled equivalently. These results do not establish that go-evm is
faster than Geth generally.

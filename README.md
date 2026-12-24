# go-evm

`go-evm` is a Go implementation of part of the Ethereum Virtual Machine (EVM), with an experimental option to execute independent transactions in a block concurrently. It also includes a policy called **predict** that tries to choose serial or parallel execution for each block.

This repository is an EVM implementation and an ongoing engineering effort—not a complete Ethereum client. Its supported instructions, fork behavior, and transaction features are limited; see [Limits and next work](#limits-and-next-work).

## The EVM, in plain terms

Ethereum smart contracts are programs stored on the blockchain. The EVM is the virtual machine that runs those programs. It processes a stream of instructions—such as adding numbers, reading or writing storage, and hashing data—and charges gas for the work. The result can include a return value, a failure, and changes to account or contract state.

A standard EVM runs the instructions for a call in order. At the transaction level, execution also has to respect transaction ordering and state: a later transaction must observe earlier changes when the two touch the same account or storage. This straightforward ordering is predictable, but independent transactions leave potential CPU parallelism unused.

## How execution works here

The EVM instruction runner executes each supported contract call. Around it, go-evm can process a block's transactions in two ways:

- **Serial:** run transactions in order, applying each transaction's state changes before moving to the next.
- **Block-STM parallel:** execute transactions speculatively on separate workers. The executor records which state each transaction reads and writes, checks that a transaction's view is still valid, and re-executes it if an earlier transaction changed something it depended on. Validated results are committed in transaction order. This can help when transactions do substantial work and touch independent state; conflicts and coordination can make it slower otherwise.

The **gear** chooses one of these modes once per block. The default **predict** policy learns from observed call work and storage slots, then estimates serial work against parallel work plus its dependency chain and coordination cost. It treats unknown calls conservatively and waits for enough observations before trusting learned slot patterns. Retry-based and timing-based policies remain selectable for experiments. The gear does not switch execution mode halfway through a block.

The choice is a prediction, not a guarantee. Training takes time, and a changed workload or stale slot history can make the choice wrong. Even when it selects the better mode, prediction itself has a cost.

## What changed and why

The work has followed measurements and correctness checks rather than assuming parallel execution is always better:

1. **Use a representation suited to EVM words.** EVM arithmetic operates on 256-bit words. The stack and arithmetic opcodes were moved from pointer-heavy `math/big.Int` values to fixed-width `uint256` values stored directly on the stack. This avoids general-purpose big-number work in common opcode paths while keeping word-sized values explicit.
2. **Make invalid stack use an ordinary execution error.** Stack underflow and overflow are checked at the instruction boundary instead of letting an opcode panic. The tests cover instruction boundaries and confirm that a failed frame reverts its state changes, consumes gas, and preserves the transaction nonce behavior consistently between serial and parallel execution.
3. **Account for memory expansion gas.** EVM memory growth has a gas cost. The implementation and tests include the tested memory-expansion behavior so gas comparisons for the measured bytecode are meaningful. This is not a claim that all fork-specific gas rules are implemented.
4. **Keep speculative state versioned and validate dependencies.** Block-STM needs to distinguish each transaction's tentative reads and writes and remove obsolete versions when retrying. This tracking is necessary for correctness, but it adds overhead and can dominate small or conflicting workloads.
5. **Use profiling to fix retry cleanup scaling.** At 5,000 transactions with 25% shared storage keys, profiling showed retry cleanup searching broadly through the MV store. The store now records which keys each transaction wrote—including estimate markers—so retry cleanup visits those keys instead of scanning the whole store. In the measured 4-worker benchmark, this reduced time per block from 1,074.2 ms to 123.7 ms at 5,000 transactions. It improved the 64- and 1,000-transaction cases too; the table below gives all three measurements.
6. **Add the gear because one execution mode does not win everywhere.** Light calls often cost less than the parallel machinery, while heavier independent calls can benefit from multiple workers. Predict tries to select between them, but current measurements show that it does not always match the faster fixed mode—especially while learning or when access patterns change.

These changes have different goals: word-sized arithmetic reduces work in the interpreter; stack and gas checks protect EVM behavior; version tracking makes speculative execution safe; the per-transaction key index addresses a measured scaling problem; and predict attempts to manage the trade-off between serial and parallel execution.

## Performance inside go-evm

The following are internal synthetic benchmarks, not comparisons with Geth. Times are median microseconds per block from ten samples, with setup outside the timed region. “Auto vs faster fixed” compares predict with the faster of serial and fixed 4-worker execution in these particular tests. A negative percentage means predict was faster in that sample set.

| Workload | Serial | Fixed 4 workers | Predict | Predict vs faster fixed |
|---|---:|---:|---:|---:|
| Light | 104.4 | 1,267 | 116.3 | +11.5% |
| Heavy independent | 5,444 | 2,310 | 2,837 | +22.8% |
| Mixed | 2,797 | 1,801 | 2,008 | +11.5% |
| Alternating light/heavy | 2,822 | 1,822 | 1,509 | -17.2% |
| 25% shared slots | 153.9 | 1,462 | 191.3 | +24.3% |
| 50% shared slots | 153.8 | 1,789 | 187.0 | +21.6% |

The practical pattern is clear: serial is a strong choice for these very light and shared-slot cases. Parallel can help heavier independent work, but predict still trails fixed parallel on the heavy and mixed rows. Alternating blocks happened to suit predict in this run; that result should not be generalized to other sequences.

### Retry-cleanup scaling result

This separate internal benchmark uses light storage transactions with 25% shared keys and fixed 4-worker Block-STM. The fix removes the broad store scan during retry cleanup; it does not remove the cost of retries or the cost of shifting entries on a heavily shared key.

| Transactions per block | Before index | With per-transaction key index | Change |
|---:|---:|---:|---:|
| 64 | 1.699 ms | 1.286 ms | -24% |
| 1,000 | 59.92 ms | 24.87 ms | -58% |
| 5,000 | 1,074.2 ms | 123.7 ms | -88% |

These figures show why profiling mattered: at the largest size, retry cleanup was doing work across unrelated keys and versions. Keeping a transaction-to-keys index made cleanup proportional to that transaction's writes instead. The index itself uses some memory; in these cases, bytes allocated increased by about 2–3%.

## Predict gear vs Geth: a matched KECCAK workload

This comparison uses official go-ethereum **v1.16.9** with a Shanghai mainnet block context. Both sides run the same KECCAK-loop bytecode, call count, empty input, zero value, and per-call gas limit. The harness checks that the tested gas totals match. Times are median microseconds per block-sized batch; ten untimed warm-up blocks are run before ten timed samples. The percentage is `(predict / Geth) - 1`; a negative value means predict took less time in this benchmark.

| KECCAK loops per call | Calls per block | go-evm predict | Geth sequential `EVM.Run` | Predict vs Geth | Predict choice in timed blocks | Gas per block, both sides |
|---:|---:|---:|---:|---:|---|---:|
| 8 | 64 | 821.3 | 773.8 | +6.1% | Serial | 40,448 |
| 8 | 1,000 | 12,680 | 11,990 | +5.8% | Serial | 632,000 |
| 8 | 5,000 | 64,040 | 60,260 | +6.3% | Serial | 3,160,000 |
| 64 | 64 | 2,455 | 4,761 | -48.4% | Parallel | 320,000 |
| 64 | 1,000 | 34,620 | 71,240 | -51.4% | Parallel | 5,000,000 |
| 64 | 5,000 | 162,200 | 361,600 | -55.1% | Parallel | 25,000,000 |

For this workload, predict stayed serial for the lighter calls and learned to use parallel execution for the heavier calls. The measured times are promising for the heavy independent KECCAK workload, but they do not mean go-evm is generally faster than Geth.

### What the Geth comparison does—and does not—measure

The Geth side calls `vm.EVM.Run` directly and sequentially for each frame. The go-evm side runs its transaction and block execution path, including predict and, for heavy cases, Block-STM. Those are not identical execution APIs or equivalent full transaction pipelines. The comparison matches the bytecode and tested gas, but it does not symmetrically include all transaction validation, intrinsic gas, fees, receipts, or block processing on both sides.

The tested Shanghai context does not make go-evm a complete Shanghai implementation: go-evm has no general fork selector, and this test exercises only the measured opcode behavior. It does not establish full state-transition or fork conformance. Geth's newer BAL-driven parallel block path is associated with a later fork and is not part of this Shanghai test. The Geth table intentionally compares predict only; go-evm's fixed worker modes are internal controls, not Geth configurations.

So read this as a result for a specific matched-bytecode experiment with a clearly stated path mismatch—not as a full client benchmark or a general claim of superiority.

## Limits and next work

- This is a **partial EVM**, not a production-complete Ethereum client. Supported opcodes and fork-specific rules are incomplete.
- The gear is experimental, chooses once per block, and cannot interrupt a block to change modes mid-execution.
- Predict can be slower than the best fixed mode, particularly during training, on light work, or after the workload's storage-access pattern changes.
- Block-STM's benefit depends on useful parallel work and independent state access. Conflicts cause retries; small transactions may not repay coordination and tracking costs.
- The benchmarks are synthetic and machine-dependent. They do not replace broad conformance tests or tests against production transaction traces.
- The Geth measurements above are not a full transaction/block apples-to-apples comparison. No general claim that go-evm is faster than Geth is supported by these results.

## Reports and reproducibility

- [Detailed Shanghai gear comparison, methodology, raw-result links, and validation](benchmarks/gethcompare/shanghai_gear_switch_report.md)
- [Predict shared-slot and slot-drift raw samples](benchmarks/predict-policy/predict_default_shared_slot_drift.txt)
- [Predict shared-slot and slot-drift benchstat summary](benchmarks/predict-policy/predict_default_shared_slot_drift_benchstat.txt)

The Geth comparison module records the Go version, machine, benchmark settings, and raw samples alongside its report. Use those artifacts and the harness when reproducing results; benchmark numbers are meaningful only with their workload and measurement setup.

If you read this far , well congratulations , the above text is a lot to take , especially for someone uninitiated in web3 , to be honest this was a very old project of mine which I had started in my 3rd year , and just wanted to finish this , learned a lot from this project and hopefully you ... the reader does the same , I eventually started this by writing each line by hand and honestly did most of the part where the major focus was replicating evm functionality , however there is this thing called "chull" in hindi which got the better of me and I decided to optimize how an EVM works , which brought me to claude and I pitched it idea of this "gear stick" and the "predictor" to avoid overhead that the gear on it's own might have added , claude developed an implementation plan and GPT-6 Luna applied it , testing and all was done by Luna only , optimizations were suggested by claude , but ultimately I did achieve something while coding with agents which I have not done since quite some time...I wasn't totally braindead I had an idea of what was going on and could actually talk to it about the optimizations it was making and have a rough understanding of what it was doing. It was an incredibly fun experiment to execute .

And yeah as the AI generated readme might have said this in the text before this is not a fully ethereum compatible end product , that would require consensus integration, chain/state management, transaction pool, RPC, persistence, sync, and operational/security hardening. go-evm is a partial EVM with experimental parallel execution—not a production-complete Ethereum EVM.

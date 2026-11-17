---
name: attribute-cost-by-disabling-stage
description: 'Use when attributing hot-path cost while a profiler is blocked, instrumentation is suspect, or benchmarks contradict. Disable the stage with a minimal throwaway probe, rerun three or more times, and gate every candidate on noise-aware median deltas before reverting the probe.'
---

# Attribute cost by disabling the stage

A profiler is one way to learn where time goes. It is often unavailable: sampling too coarse, symbols missing, or access restricted. When the open question about a stage is binary, disabling the stage answers it in one run.

Apply it when a stage timing needs classification as work or overhead, when instrumentation would perturb the measurement, or when a hypothesis reads `if X is the cost, removing X changes the total by roughly X`.

## Procedure

1. Size the ceiling before spending runs. If zeroing the stage entirely still misses the target, no probe on it can matter.
2. Establish a noise-aware baseline. Run the benchmark three or more times and take the median, never the best or the mean. Pin CPUs, for example with `taskset -c <set>`, and record the spread. If the standard deviation exceeds about 20 percent of the median, fix measurement noise before interpreting anything.
3. Phrase the question as a binary, such as whether the stage is genuine compute or dispatch overhead. Vague questions do not yield to this method.
4. Disable or neutralize the stage with the smallest possible edit. Route around it with a constant, set a threshold to an extreme, or force a fast path on. The probe measures, it does not ship.
5. Rerun three or more times and compare medians. A large delta means the stage is real work. A flat delta means it was overhead or already off the critical path.
6. Read the delta for the next question, not only for the answer. The ratio between the two stage timings often exposes the real constraint.
7. Revert the probe. It was an instrument, not a change.

## Candidate gates

- Reject any saving under about 1.05 times median over median. Sub-noise wins are coin flips.
- Treat a stage saving that does not move the total as a rejection, and as information: the cost relocated somewhere unexamined.
- Test both directions around any tuned constant, because sweeps are not monotonic. More threads, bigger batches, or larger caches can be worse.
- Revert losers and keep their numbers. The measurement is the durable artifact, the code is not.

## Worked example

- A per-block crypto stage of under a millisecond sat between two explanations, signature work or thread-pool dispatch, and the profiler was blocked.
- Forcing the serial path doubled the total and quadrupled the stage time, which proved the work genuine.
- The exposed ratio mattered more than the binary answer. A 3.6 times gain from a 16-thread pool pointed at pool width as the binding constraint.
- Widening the pool won 1.10 times where four earlier prepare-phase candidates had all missed.

## Traps

- Concurrent load: a background job, a sync, or a compiler run during the measurement silently inflates everything. Wait for quiet, for example `while pgrep -x <compiler>; do sleep 5; done`, check the load average, and rerun anything measured under contention.
- Unpinned can be slower than pinned on a shared box, because the run contends for every core instead of owning a few. Verify rather than assuming more CPUs is better.
- Per-iteration timers on a hot loop can cost more than the thing they measure. If adding histograms changes the total, the histograms are the finding.
- Harness cost can sit inside the comparison while the reference pays none. Decompose fetch, decode, and setup before quoting a cross-tool ratio, and state which side pays what.
- A baseline captured at another time under unknown load carries unknown uncertainty. Say so when quoting against it.

## Verify

The measurement record holds baseline and disabled-run medians with their spread. Every kept delta clears the noise floor, and the working tree shows the probe reverted.

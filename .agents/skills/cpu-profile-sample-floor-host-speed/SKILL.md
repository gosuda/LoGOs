---
name: cpu-profile-sample-floor-host-speed
description: Use when a CPU-profile test with a sample-count floor passes on the dev host but fails or times out on CI or another machine.
---

# CPU-profile tests with a sample floor fail on a faster host

## Symptom

- A test profiles a busy loop and requires at least N samples (for example `floor 50` or `floor 200`).
- On the developer host it passes. On a hosted CI runner every retry logs the same small count (for example `27 of 27 samples`), the test burns its whole deadline, and the package hits the default 10 minute timeout.
- Several such tests in one package time out together, so the last one is reported as "still running" in the timeout panic.

## Cause

The profiler samples at a fixed rate per CPU second (100 Hz by default in Go). A test that profiles a fixed amount of work gets `rate * cpu_seconds` samples. A faster CPU finishes the same work in less CPU time, so the count is lower and is the same on every retry. Retrying an identical workload can never reach the floor.

Check: the per-attempt sample counts in the log are nearly constant. A noisy host gives varying counts; a too-small workload gives a flat line.

## Fix

Keep the floor, the assertions, and the deadline. Scale the workload from the measurement:

- After an attempt with `total > 0` samples under the floor, multiply the work by `max(ceil(2 * floor / total), 2)`.
- After an attempt with 0 samples, double the work.
- Cap the work so one attempt stays well under the deadline. The deadline stays the outer bound and keeps its failure message.
- Put the arithmetic in one small helper and call it from each retry loop. Scale each profiled side on its own count when a test compares two profiles.

Go shape:

```go
func growProfileWork(total, floor int, work, maxWork uint64) uint64 {
	factor := uint64(2)
	if total > 0 {
		factor = max((2*uint64(floor)+uint64(total)-1)/uint64(total), factor)
	}
	return min(work*factor, maxWork)
}
```

## Proof

The developer host usually meets the floor on the first attempt, so a local pass does not exercise the scaling path. State that, and take the run on the faster machine as the proof. Do not lower the floor, add a skip, or raise the deadline to get green.

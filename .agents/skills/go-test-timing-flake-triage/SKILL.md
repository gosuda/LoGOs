---
name: go-test-timing-flake-triage
description: "For Go CI load-flake triage: distinguishing timing-bound test failures from real defects via isolated reruns, shard shapes, and baseline attribution."
---

Triage protocol for Go test failures that look load-related in CI or parallel local runs.

## Signature classes
- Wall-clock assertions: `exceeds N seconds`, `time.Since(ts) > tolerance`, rate-bucket refill windows, "waiting for X: closed 1011" after a `time.Sleep`. These flake when host load inflates startup past the assertion's budget.
- Allocation/GC cycle tests (e.g. NearCap): fail deterministically on overloaded hosts, pass on idle ones.
- `fork/exec .../pkg.test: no such file or directory`: tmpfs/build-cache artifact from killed parallel runs, not a code failure. Retry before attributing.
- testcontrol-panic: `tailscale.com` `testcontrol.Server received unhandled request` — known vendored-harness panic under parallel load; the project hook retries it once automatically.

## Protocol
1. Run the named test isolated: `go test -count=2 -run '^TestX$' ./pkg/` — pass twice locally = strong flake signal, not proof.
2. Run in CI's serial shape if the repo shards tests (e.g. `scripts/ci-test.sh docs-budget`): same failure under serial = the test's own timing bound vs host speed; different = parallelism.
3. Baseline attribution: run the test at the diff's parent in a detached worktree — fail at baseline = proven unrelated to the diff; this is the only attribution that counts as evidence.
4. Report per-test cause status: grounded (shard list / hook flake list / baseline run) vs unverified. Never say "known flake" for a test with no shard membership or baseline run.
5. Retry authority: `gh run rerun <run-id>` for whole runs, `gh api -X POST repos/<o>/<r>/actions/jobs/<job-id>/rerun` for one job — outward acts requiring approval; one rerun is a reasonable ask, repeated reruns are not a fix.

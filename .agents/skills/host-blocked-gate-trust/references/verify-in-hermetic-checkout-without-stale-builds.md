---
name: verify-in-hermetic-checkout-without-stale-builds
description: 'Use when running a release, compatibility, or performance gate in a separate clean checkout that a hermetic sync isolates. Freshen what was synced, watch the build compile, and classify harness artifacts before diagnosing code. Not for classifying one failing test as pre-existing. Use classify-flaky-suite-failure.'
---

# Verify in a hermetic checkout without grading a stale build

A verification checkout separate from the working tree is right when the main tree cannot host the gate. Examples: a vendored read-only reference the build mutates, generated data inside a fingerprinted root, or a matrix rebuilding artifacts in place. It introduces three failure modes that look exactly like code defects, and all three are harness artifacts.

## Procedure

1. Sync only what changed: enumerate from `git status --porcelain=v1 --untracked-files=all`, skipping the vendored reference, build output, and `node_modules`.
2. Verify parity afterward by comparing bytes of every tracked file, not by trusting the copy loop. Include generator-owned output directories, which may be gitignored and therefore invisible to `git status`.
3. Freshen mtimes of everything synced (first trap below).
4. Build, and confirm from the output that the changed crates or packages actually compiled.
5. Run the gate.
6. On failure, classify before diagnosing: stale build, degraded reference, machine load, or a real defect. Only the last one belongs to the change.

## Trap: mtime-preserving sync grades a stale binary

1. `shutil.copy2`, `cp -p`, and `rsync -a` preserve the source mtime. If the destination's build artifacts are newer than the freshly copied sources, cargo/make/tsc consider everything up to date and skip the rebuild. The gate then grades the previous binary.
2. The tell is a build finishing far too fast after syncing changed sources:
   ```
   Finished `dev` profile [unoptimized + debuginfo] target(s) in 0.34s
   Finished `release` profile [optimized] target(s) in 0.29s
   ```
   That is a skipped build, not an incremental win.
3. Freshen the mtimes of everything synced, then build:
   ```python
   import os, time
   now = time.time()
   for rel in synced_files:
       f = dst / rel
       if f.exists():
           os.utime(f, (now, now))
   ```
4. Confirm the build actually compiles the touched crates: a gate result from a build nobody watched compile is not evidence.

## Trap: the vendored reference tree degrades

1. A long-lived scratch checkout accumulates damage: a pruned `node_modules`, a missing `package.json`, an absent lockfile, a `.git` pointer that no longer resolves. Symptoms are resolution errors for packages that clearly exist, or a gate failing on `ENOENT ... /package.json`.
2. Do not install into a vendored reference to fix this: that can move it off its pin. Restore the pinned content from the authoritative checkout's git objects, preserving the installed dependency tree:
   ```bash
   git -C <main>/.references/<vendor> archive HEAD \
     | tar -x -C <candidate>/.references/<vendor>
   ```
   `git archive HEAD` gives the committed state, which is what pinned means, not the main tree's working copy that may carry generated mutations.

## Trap: load-sensitive rows fail while fanned out

1. Performance and latency rows (`Nx speedup`, `p99 < Nms`) measured while subagents and parallel builds are running fail by a hair, such as `2.977x < required 3.000x`. That is a measurement of the machine, not of the change.
2. Do not accept it as passing and do not silently retry until green. Establish the build is not stale, quiesce the machine, and re-run the whole gate end to end.
3. A performance row that only passes when re-run in isolation is stated plainly in the report. For per-test timeouts under parallel load, use `classify-flaky-suite-failure`.

## Verify

The build output shows the touched crates compiling and parity was byte-checked. Any invalidated first run is reported alongside the clean run. `31 of 31 after rebuilding a checkout whose sync had preserved mtimes` is honest, while a bare `31 of 31` hides a discarded run.

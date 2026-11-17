---
name: go-thread-count-debug
description: "Diagnose Go runtime thread-count inflation (SetMaxThreads/thread exhaustion, mcount spikes, GC worker M-minting) on a Go toolchain fork or upstream."
---

# Diagnosing Go thread-count (mcount) anomalies

Use when a Go runtime creates more OS threads (Ms) than expected: `fatal error: thread exhaustion`, `SetMaxThreads` throwing at set time, or schedtrace `threads=` far above an upstream control.

## Evidence ladder (run in order, stop when one step names the cause)

1. **Reproduce and get the throw site.** `GODEBUG=schedtrace=50 go test <pkg>`. Parse `SCHED … threads=N idlethreads=N spinningthreads=N` lines. `idlethreads` near `threads` means Ms were created then parked (creation outran reuse); the ramp timestamp shows the triggering phase (test startup vs first GC vs syscall burst).

2. **Upstream control.** Run the identical binary/test under a stock `go` of the same version (`go env GOEXPERIMENT` to compare default experiment sets, and `git log v<base>..v<upstream> -- src/runtime` to rule out upstream point-release fixes). Same load, same host: the `threads=` peak delta isolates fork-caused inflation.

3. **Feature bisect by env, cheapest first:** `GOGC=off` (kills mark-cycle wakes; pass ⇒ GC-driven), `GOGC=100000` (same, keeps GC linked), `GOEXPERIMENT=no<feat>` per fork experiment, `GOMAXPROCS=<small>` (pass ⇒ core-count-scaled), `-ldflags=-X=runtime.<mode>=<off>` for link-time mode vars.

4. **M-count attribution in a panic dump:** `grep -o ' m=[0-9]*' | sort -u | wc -l` counts attached Ms; parked Ms hide in `nmidle`, so count goroutine states instead: `grep 'gp=' | sed 's/.*\[\(.*\)\]:.*/\1/' | sort | uniq -c`. `N` `GC worker (idle)` goroutines at `GOMAXPROCS=N` is normal for both forks; workers with `m=nil` hold no thread.

5. **Code audit for mint sources.** Ms are created only via `newm` (`wakep` after `mget` misses, `startm`, `startTheWorldWithSema`, `newosproc`-equivalents). Search the runtime diff vs the upstream base (`git diff <base> -- src/runtime | grep '^+' | grep 'newm\|wakep()'`); if zero, the inflation is demand-side (more runnable work), not a new mint path. Check any code that computes dedicated-GC-worker counts (e.g. `dedicatedMarkWorkersNeeded`, custom pacer) since each dedicated worker pins an M for the cycle.

## Gotchas

- `SetMaxThreads(n)` throws at set time when `mcount() > n`. A cap set *after* a mint storm can never be saved by bounding the mint source; check `mcount()` vs the cap ordering first.
- `git diff` may invoke an external diff driver (`difft`) that truncates output; always `git diff --no-ext-diff` when grepping diffs.
- Worker-creation loops like `gcBgMarkStartWorkers` look serial (ready-channel) and should reuse Ms; a mint per worker means each `go gcBgMarkWorker` `wakep`s into an empty idle pool, i.e. the *demand* (runnable burst), not the creation loop, is the anomaly.
- Bounded-dedicated fixes (e.g. `maxmcount - mcount() - gomaxprocs` headroom) help only programs that cap *before* GC pressure; they cannot retroactively shrink an existing pool, and fractional/idle worker wakes plus post-STW `startm` still mint.

## Probe recipe

Minimal mcount probe: `pprof.Lookup("threadcreate").Count()` printed at start, after a parallel goroutine burst, after `runtime.GC()`s, and after blocking-goroutine phases. Run under fork and upstream `go run`; matching counts ⇒ the inflation is under *real* load (test binary), not the idle paths.

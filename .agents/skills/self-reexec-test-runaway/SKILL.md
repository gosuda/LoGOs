---
name: self-reexec-test-runaway
description: "Use when host load explodes (thousands of processes named exe or pkg.test), a Go test hangs in a subprocess wait, or orphan test binaries remain after a run: a test binary that re-executes itself (via /proc/self/exe or os.Executable) without a TestMain helper dispatch recurses. Diagnosis, safe mass kill, bounded reruns, and the fix."
---

# Self-re-executing test runaway

## Symptom

- Load average in the thousands; `ps -eo comm= | sort | uniq -c` shows hundreds or thousands of `exe` (a process started from `/proc/self/exe`) or `<pkg>.test`.
- `ps -eo pid,ppid,args` shows a chain: each process is `/proc/self/exe __helper … /tmp/TestName…`, and its parent is the previous one.
- A test times out inside a `select` or `cmd.Wait` on a subprocess, or passes while leaving orphan processes (CI logs on Windows show "killed orphan <pkg>.test").
- Tens of thousands of `/tmp/TestName*` directories; tmpfs inode use climbs.

## Cause

Product code starts a helper by re-executing its own binary with a mode argument (`__shim`, `__worker`, …). Under `go test` that binary is the TEST binary. If the package has no `TestMain` that dispatches the mode before `m.Run()`, the child runs the whole test suite again, reaches the same test, and spawns the next child. A timing race may end the chain early and hide the defect, so the test passes on the base and runs away once the race is fixed or the host is loaded.

## Kill it

`pkill -f <pattern>` loses: reading every command line is slower than the chain respawns, and a pattern in your own shell's command line kills that shell (use `[T]estName`, and put loops in a script file).

Freeze by name first, then kill by command line:

1. Loop over `/proc/<pid>/stat`; for every process whose comm equals `exe` (or the test binary name) and whose state is not `T` or `Z`, send `SIGSTOP`. Repeat until a pass finds none running and the count is stable three times. Matching on comm reads one small file per process and outruns the chain.
2. For each frozen process read `/proc/<pid>/cmdline`: `SIGKILL` when it contains the test name, `SIGCONT` otherwise (other legitimate `exe` processes resume unharmed).
3. Repeat once; the second pass should find zero. Confirm independently with `pgrep -fc '[T]estName'` and `ps -eo comm= | grep -c '^exe$'`.
4. Delete the leftover temp directories (`find /tmp -maxdepth 1 -type d -name 'TestName*' -exec rm -rf -- {} +`); moving them to a graveyard on the same tmpfs frees no inodes.

## Rerun safely

Run any test that can spawn the chain inside a bounded scope, and count what it leaves:

```
TMPDIR=<private dir> systemd-run --user --scope --quiet --unit=<u> \
  -p TasksMax=400 -p RuntimeMaxSec=<s> timeout -k 3 <s> <test binary or go test …>
systemctl --user show <u>.scope -p TasksCurrent --value   # leftover tasks
systemctl --user kill --signal=KILL <u>.scope
```

Evidence shapes: base passes but leaves N tasks (latent recursion); with the fix zero tasks and one temp dir; without the dispatch the scope hits `TasksMax` (red).

## Fix

- Add `TestMain` to every package whose tests run the real launcher, dispatching each helper mode to the same entry point the product `main` uses, before `m.Run()`. Mirror a package that already does it.
- Then recheck the test's own assumptions: a test that injected its failure "after the first byte of output" or relied on the child never exiting only passed because the helper was broken. Make the injected fault independent of timing.
- Land the dispatch before any change that removes the masking race.
- Until it lands, forbid workers from running that package's tests or `./...`; only the orchestrator runs them, inside a scope. A pre-commit hook that runs the whole suite counts as such a run.

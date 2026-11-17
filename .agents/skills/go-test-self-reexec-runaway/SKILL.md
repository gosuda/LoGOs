---
name: go-test-self-reexec-runaway
description: "Use when host load explodes or a Go test hangs and ps shows hundreds of processes named exe or pkg.test re-running a test binary: diagnose a missing TestMain helper dispatch, kill the fork chain, and bound later runs."
---

# Go test self-re-exec runaway

A Go test that starts a real subprocess runner can re-execute its own test binary (`/proc/self/exe <helper-arg> ...`, or `os.Executable()`). If the package has no `TestMain` that dispatches that helper argument before `m.Run()`, the child runs the whole test suite again and spawns the next child. Observed in gosuda/dalgona: one test reached 56,759 processes and load average 10,701, and looked like "host load" and "a 600 s hang" for hours.

## Recognize it

- Load average in the hundreds or thousands, many test timeouts in unrelated packages.
- `ps -eo comm= | sort | uniq -c | sort -rn | head` shows hundreds of `exe` (a process started from `/proc/self/exe` gets that name) or `<pkg>.test`.
- `ps -eo pid=,ppid=,args=` for those: each process's parent is the previous one, and the args carry a helper word (`__shim`, `__search`, ...) plus a temp dir named after one test.
- Thousands of `/tmp/<TestName>NNNN` directories; tmpfs inode use climbs.
- A latent form exists too: the test passes but leaves orphan helper processes, because a race ends the chain early. Fixing that race elsewhere turns the latent chain into an endless one.

## Kill the chain

`pkill -f <pattern>` in a loop loses: matching full command lines over 100k+ threads is slower than the chain respawns, and a steady state of about 100 survivors remains. `pkill -f` can also kill your own shell when the pattern text is in its command line (use `'[T]estName'`, or a script file).

Freeze first, then kill:

1. Loop over `/proc/*/stat`, and `SIGSTOP` every process whose name (the `(comm)` field) is `exe` (or the test binary name) and whose state is not `T` or `Z`. Matching on `comm` is cheap. Repeat until a pass finds none running and the count is stable 3 times.
2. For each frozen pid read `/proc/<pid>/cmdline`: `SIGKILL` when it contains the test name, `SIGCONT` otherwise (other legitimate `exe` processes).
3. Repeat until a pass kills nothing. Verify with an independent `pgrep -fc '[T]estName'` = 0.
4. Delete the leftover temp dirs (`find /tmp -maxdepth 1 -type d -name '<TestName>*' -exec rm -rf -- {} +`); they are regenerable and can exhaust tmpfs inodes. Check `df -i /tmp`.

Do this in Python (`os.kill`, `/proc` reads) or a script file, not an inline shell loop.

## Fix the cause

- Add or extend `TestMain` in every package whose tests start the real runner: dispatch each helper argv the product's `main` dispatches to the same entry points, then `os.Exit(m.Run())`. Mirror a sibling package that already does it.
- Re-check the test that passed only because the broken child never exited. A fault injected "at offset > 0" may never fire once the helper works and returns everything in one read; make the injection unconditional.
- Land the dispatch fix BEFORE any fix that removes the race which was hiding the chain.

## Bound every later run

- Run suspect packages only inside a scope: `systemd-run --user --scope --quiet --unit=<name> -p TasksMax=400 -p RuntimeMaxSec=<n> timeout -k 3 <n> <test binary or go test ...>`, with a private `TMPDIR`. Afterwards read `systemctl --user show <name>.scope -p TasksCurrent --value` (leftover tasks mean a leak) and `systemctl --user kill --signal=KILL <name>.scope`.
- Red evidence for the fix: without the dispatch the scope hits `TasksMax`; with it, zero leftover tasks and one temp dir per test run.
- Forbid parallel workers from running that package (and `./...`) until the dispatch fix has landed; a pre-commit hook that runs `go test ./...` counts.
- Before blaming host load for timeouts in untouched packages, check for this pattern, then prove load-class by running the failed tests on the unmodified base once the host is calm.

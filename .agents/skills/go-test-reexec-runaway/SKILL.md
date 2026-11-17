---
name: go-test-reexec-runaway
description: "Use when host load explodes or a Go test hangs and ps shows hundreds of processes named exe or pkg.test re-running themselves: diagnose a test binary that re-executes itself without TestMain dispatch, kill the chain, and bound later runs."
---

# Go test re-exec runaway

A Go test that starts a real process runner which re-executes the current binary (`os.Executable()` or `/proc/self/exe` with a helper argv such as `__shim`) recurses when the test binary has no `TestMain` dispatch for that argv: the child runs the whole test suite again and spawns the next child. Observed: 56,759 processes, load average 10,701, two host restarts blamed on "load".

## Recognize it

- Load average in the hundreds or thousands with few real builds running.
- `ps -eo comm= | sort | uniq -c | sort -rn | head` shows hundreds of `exe` (binary started through `/proc/self/exe`) or `<pkg>.test`.
- `ps -eo pid=,ppid=,args=` shows a chain: each process's parent is the previous one, and the argv holds a `t.TempDir()` path named after one test.
- Thousands of `/tmp/<TestName>*` directories; tmpfs inodes fill up.
- A timing race can hide it: the test passes on the base code and leaks only a few tasks, then never ends once an unrelated fix removes the race. A "hang inside select with a goroutine in `os/exec.(*Cmd).Wait`" is the same defect.

## Kill it

`pkill -f <pattern>` loops lose: scanning command lines of 400k threads is slower than the chain spawns. Also `pkill -f PATTERN` kills your own shell when the pattern text is in its command line; write the pattern as `[T]estName`.

1. Freeze by process NAME (reads only `/proc/<pid>/stat`, fast): send `SIGSTOP` to every process whose comm is `exe`, repeat until no such process is running and the count is stable for 3 passes.
2. For each frozen process read `/proc/<pid>/cmdline`: `SIGKILL` when it holds the test name, `SIGCONT` otherwise.
3. Repeat until a pass kills nothing. Verify independently: `pgrep -fc '[T]estName'` prints 0.
4. Delete the leftover temp dirs (`find /tmp -maxdepth 1 -type d -name '<TestName>*' -exec rm -rf -- {} +`); moving them to a trash dir on the same tmpfs frees no inodes.

Do this in a real script or a Python cell; heredocs and `$(...)` loops in a one-line shell tool can fail silently.

## Fix it

- Add `TestMain` to every test package whose tests spawn the real runner: dispatch each helper argv (`__shim`, `__search`, ...) to the product's own entry point and `os.Exit` before `m.Run()`. Mirror a sibling package that already does it.
- Then re-check the test itself: a test that injected a failure "after the first byte of output" may have passed only because the broken child never exited. Make the injected failure unconditional.
- Land the dispatch fix before any change that removes the masking race, and before any hook that runs `go test ./...`.

## Bound every later run

Run anything that can spawn the chain inside a scope with a hard task limit, and stop the scope afterwards:

```
systemd-run --user --scope --quiet --unit=<name> -p TasksMax=400 -p RuntimeMaxSec=180 \
  timeout -k 3 120 <test binary or go test ...>
systemctl --user show <name>.scope -p TasksCurrent --value   # leftover tasks = leak evidence
systemctl --user kill --signal=KILL <name>.scope
```

Red and green by task count: without the dispatch the scope hits `TasksMax`; with it the run leaves no tasks. Set `TMPDIR` to a private directory so the number of `<TestName>*` dirs counts recursion levels.

## Orchestration rules that follow

- Forbid subagents from running the affected packages or `./...`; the orchestrator runs them bounded.
- Before blaming "host load" for timeouts in untouched packages, list processes by name; then prove load-class by rerunning the failed tests on the unmodified base on a calm host.
- When many workers rebuild one stacked patch series with a shared helper, allow only one writer at a time, and make each save check that the patch lists only its own files.
- Workers that skip formatters and lint still produce patches a pre-commit hook rejects: the orchestrator must format and lint the combined tree once before the first landing, then return each issue to the patch that introduced it.

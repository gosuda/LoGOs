---
name: contain-self-respawning-test-processes
description: "Use when host load explodes into the thousands during test runs, or a Go test hangs while hundreds of processes named exe or pkg.test appear: find a test binary that re-executes itself, kill the chain, and bound later runs."
---

# Contain self-respawning test processes

A Go test that starts a real subprocess runner can re-execute its own test binary (`/proc/self/exe <helper-arg> ...`). If the package has no `TestMain` that dispatches that helper argument before `m.Run()`, the child runs the whole test suite again and spawns the next child. One observed chain reached 56,759 processes and a load average above 10,000, and it caused a 600 s test hang that looked like a flake.

## Recognize it

- Load average in the thousands with few distinct commands.
- `ps -eo comm= | sort | uniq -c | sort -rn | head` shows hundreds of `exe` (the comm of anything started from `/proc/self/exe`) or `<pkg>.test`.
- `ps -eo pid=,ppid=,args= | awk '$3 ~ /self\/exe/' | head` shows each process parented by the previous one, with one test name in the temp path of every command line.
- A timeout dump shows the test in a `select` while a reaper goroutine sits in `os/exec.(*Cmd).Wait`.
- A latent form passes its test but leaks tasks: run it in a scope and read `TasksCurrent` afterwards.

## Kill it

Plain `pkill -f <pattern>` loops lose: matching full command lines across hundreds of thousands of threads is slower than the chain spawns, and survivors refill it.

1. Tell every worker to stop starting test runs.
2. Freeze by process NAME first (reads only `/proc/<pid>/stat`, so it is fast), repeat until no member is running and the count is stable, then read each frozen process's `cmdline`: `SIGKILL` the ones that match the test, `SIGCONT` the rest. Do it from one Python process that walks `/proc` directly.
3. Recheck with an independent count (`pgrep -fc '[T]estName'`). Expect one retry pass.
4. Delete the leftover temp directories (`/tmp/<TestName>*`); tens of thousands of them can exhaust tmpfs inodes. They are regenerable, so `rm -rf` is correct and a trash move would keep the inodes.

Pitfalls seen:

- `pkill -f 'TestName'` kills the shell that runs it, because the pattern is in the shell's own command line. Use a bracket pattern, `'[T]estName'`, or put the script in a file.
- Freezing without killing lets the frozen set grow while unfrozen members keep spawning. Freeze to a stable count, then kill at once.
- Inline loops with `$(...)` can fail silently in some agent shells. Put the loop in a script file or a Python cell.

## Bound every later run

Run any test that can spawn the chain inside a transient scope with a task cap and a time cap, then stop the scope:

```bash
systemd-run --user --scope --quiet --unit="$unit" \
  -p TasksMax=400 -p RuntimeMaxSec=140 \
  timeout -k 3 120 ./pkg.test -test.run '^TestName$' -test.count=20
systemctl --user show "$unit.scope" -p TasksCurrent --value   # leftover tasks
systemctl --user kill --signal=KILL "$unit.scope"; systemctl --user stop "$unit.scope"
```

Set `TMPDIR` to a private directory for the run and count `<TestName>*` directories in it: more than one per test invocation means recursion. Run landing hooks that execute the whole suite inside a scope too (`TasksMax` in the thousands).

## Fix the root

- Add a `TestMain` to each package whose tests start the real runner: dispatch every helper argv the product's own `main` dispatches (`__shim`, tool helper modes) to the same entry points, then call `m.Run()`. Mirror a package that already does it.
- Land that fix before any change that removes a race which was hiding the recursion (for example a fix that makes a freshly started process report alive at once).
- Re-read the test that "passed" during the recursion: it may have depended on the child never exiting. One such test injected a read failure only after the first byte of output, which a working helper delivers together with its exit; inject the failure unconditionally instead.
- Proof: red is a run without the dispatch that hits the task cap; green is `-count=20` with zero leftover tasks.

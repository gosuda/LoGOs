---
name: kill-self-reexec-test-runaway
description: "Use when host load explodes into the thousands during Go test runs and ps shows hundreds of processes named exe or a test binary re-running itself: find the self-re-exec chain, kill it for good, and bound later runs."
---

# Kill a self-re-executing test runaway

A Go test that starts a real subprocess runner can re-execute its own test binary (for example through `/proc/self/exe __shim ... -- /proc/self/exe __helper`). If the package has no `TestMain` that dispatches those helper arguments before `m.Run`, the child runs the whole test suite again and spawns the next child. Observed: 56,759 processes, load average above 10,000, two host restarts, and unrelated timing-sensitive tests failing in pre-commit hooks.

## Recognize it

- Load average in the hundreds or thousands with few real builds running.
- `ps -eo comm= | sort | uniq -c | sort -rn | head` shows hundreds of `exe` (the name of a process started from `/proc/self/exe`) or `<pkg>.test`.
- `ps -eo pid=,ppid=,args= | awk '$3 ~ /self\/exe/' | head` shows a chain: each process's parent is the previous one, and the args carry a test temp directory such as `/tmp/TestName123/...`.
- A test "hangs" in `os/exec.(*Cmd).Wait` or in a select that waits for an exit record.
- A latent form passes on the base tree but leaves orphans; a fix that removes a timing race elsewhere can turn it into an endless chain.

## Kill it

Plain `pkill -f` in a loop loses: reading every command line takes longer than the chain needs to respawn, and it settles at about 100 live processes. Freezing by full command line is too slow as well.

1. Tell every worker to stop starting tests.
2. Freeze by process NAME, which is cheap: scan `/proc/<pid>/stat`, `SIGSTOP` every process whose comm is `exe` (or the test binary name), and repeat until no such process is still running and the count is stable for three passes.
3. Then read `/proc/<pid>/cmdline` of the frozen set: `SIGKILL` the ones that match the test pattern, `SIGCONT` the rest.
4. Repeat until a pass kills nothing. Do this in a Python or Go loop, not in shell `pkill` calls.
5. Verify independently: `pgrep -fc '[T]estName'` prints 0. Use the bracket form so the pattern cannot match your own shell; a bare pattern makes `pkill -f` kill the shell that runs it.
6. Delete the test's temp directories (`find /tmp -maxdepth 1 -type d -name 'TestName*' -exec rm -rf -- {} +`); a runaway can leave 100,000 of them and exhaust a tmpfs inode limit.

## Fix the cause

- Add a `TestMain` to the package that dispatches every helper argv the runner can pass (`__shim`, `__search`, ...) to the product entry points before `m.Run`, mirroring a sibling package that already does it.
- Check the test itself afterwards: it may have passed only because the broken child never exited (for example an injected failure that needs a second read). Make such injection unconditional.
- Land the dispatch fix BEFORE any change that removes the race which hid the chain, and before any hook that runs the whole suite.

## Bound every later run

Run any test that can spawn the chain inside a systemd scope, and stop the scope afterwards:

```
systemd-run --user --scope --quiet --unit=<name> -p TasksMax=400 -p RuntimeMaxSec=180 \
  timeout -k 3 120 <test binary or go test ...>
systemctl --user show <name>.scope -p TasksCurrent --value   # leftover tasks = leak evidence
systemctl --user kill --signal=KILL <name>.scope
```

Leftover tasks after a passing test are red evidence for the leak; hitting `TasksMax` is red evidence for the runaway. Forbid workers from running that package at all until the fix lands; the orchestrator runs it bounded.

## Attribution

A pre-commit hook that fails in packages the patch does not touch, during such a run, is load-class. Prove it later by running those exact tests on the unmodified base on a calm host.

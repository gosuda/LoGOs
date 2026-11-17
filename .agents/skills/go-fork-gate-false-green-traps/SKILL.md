---
name: go-fork-gate-false-green-traps
description: "Use when running go test gates, testdir fixtures, or git bisect inside a Go toolchain source tree or fork worktree (GOROOT = the checkout): a baseline \"ok\" may prove nothing because of a stale installed compiler, a -run filter split at slashes, or a wrong bootstrap."
---

# Go fork gate false-green traps

Use this when the checkout under test is itself the Go toolchain (GOROOT is the worktree) and you compare a tip with a baseline, or bisect.

## 1. The installed compiler can be stale

- `go test cmd/internal/testdir` and `cmd/go` script tests run the compiler binary in `pkg/tool`, not the sources.
- After a checkout, cherry-pick, or bisect step, run `go install cmd/compile cmd/go` before any fixture or script test.
- A baseline worktree that "passes" may hold binaries from an older commit. Rebuild it before you call a failure a regression.
- Tests of the compiler packages themselves (`go test cmd/compile/internal/...`) compile from source and are not affected.

## 2. `-run` patterns are split at every slash

- `go test -run` splits the pattern at `/` and matches each part against one level of the test name. A subtest name that contains slashes is split the same way.
- `-run 'Test/dir/(sub/a|other/b).ext'` is broken: the slash inside the parentheses cuts the group. The run can print `ok` with zero selected fixtures.
- Write one path per run (`-run 'Test/dir/sub/a'`), or keep alternation inside one level (`-run 'Test/dir/(run|compile)/const_for'`).
- Prove selection once with `-v` and grep for `--- PASS: <full name>`. An `ok` line alone is not evidence. Use `-count=1`.

## 3. Bisect checks before you trust "first bad commit"

- Test the good endpoint yourself, with a rebuilt toolchain. `git bisect` never tests it. If the first commit after the base is reported bad, suspect that the base is bad too.
- The bisect script must rebuild (`go install ...`, exit 125 on build failure) and then run one single-path test.
- After `git bisect reset`, rebuild the tip toolchain again.

## 4. Bootstrap for `make.bash` in a new worktree

- If `GOROOT_BOOTSTRAP` points at a path that no longer exists (for example an upgraded Homebrew Cellar version), `make.bash` falls back to the system Go without warning beyond the "Building Go toolchain1 using ..." line. An old system Go fails on newer standard-library calls.
- Read the first log lines. Use an already built sibling worktree of the same fork as `GOROOT_BOOTSTRAP`.

## 5. Concurrent writers in one GOROOT worktree

- A worker that runs `go install` while another gate runs in the same worktree makes that gate test mixed sources. Give one owner the toolchain at a time, or hold the worker (read and plan only) until the gate ends, then tell it to rebuild.
- After landing commits under a live worker, tell it to rebuild before its next test, and rerun its checks yourself on the final tree.

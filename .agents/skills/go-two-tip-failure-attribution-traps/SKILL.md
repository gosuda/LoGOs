---
name: go-two-tip-failure-attribution-traps
description: "Use when deciding whether a Go test failure (especially in a Go toolchain fork or cmd/internal/testdir) is a regression between two commits: -run patterns that silently select nothing, stale toolchain binaries, bisects built on them, and intermittent failures that look tip-specific."
---

# Go two-tip failure attribution traps

Use this before you write "passes on the old tip" or "commit X caused it".

## 1. Prove the subtest ran

- `go test -run` splits the pattern at every `/`, also inside parentheses. `-run 'Test/logos/(compile/a|codegen/b).lgo'` selects nothing useful and prints `ok`.
- Never put `/` inside a group. Use one path per run, or a group inside one path element: `-run 'Test/logos/(run|compile)/const_for'`.
- A path element is an unanchored regexp. `Test/logos` also matches `Test/escape_logos_pointee.go`.
- Run once with `-v` and grep for `--- PASS: <full subtest name>`. An `ok` line without that name proves nothing.

## 2. Rebuild the toolchain at each commit

- In a Go source tree, `bin/` and `pkg/tool` do not follow `git checkout`. Run `go install cmd/compile cmd/go` (add `std` when runtime or library sources differ) before every measurement.
- A driver that is a copy of `bin/go` (for example a renamed front-end binary) is not refreshed by `go install`. Copy it again.
- `make.bash` needs a bootstrap that can compile the tree. If the system Go is too old (`undefined: strings.X`), set `GOROOT_BOOTSTRAP` to an already built checkout of the fork.
- A `git bisect run` script must do the install step itself and exit 125 when the build fails. Recheck a bisect result that used a multi-path `-run` filter.
- testdir with `-count` above 1 can fail on an unrelated test with a missing `importcfg`. Loop `-count=1` runs instead.

## 3. Intermittent failure that appears on one tip only

1. Sample both tips interleaved (A, B, A, B) so both see the same host load. Keep each failure log. Small counts mislead: 0 of 52 against 4 of 55 was a coincidence.
2. Prove whether the program differs before you bisect:
   - list changed sources outside the front end: `git diff --stat A B -- src ':!<frontend dirs>' ':!*testdata*'`;
   - build the test program with each toolchain (`-trimpath`) and compare `go tool objdump -s '^main\.'` with addresses stripped, and `go tool nm -size` sorted by name. Identical output means the compiler is not the cause.
3. If the machine code is identical, look for a hidden assumption in the test. Seen: a loopback test dialed its own listener and trusted that the next `Accept` returned that connection. A foreign connection shifted every later round by one, so reads returned `EOF` early by exactly the test's own hold delay.
4. Reproduce deterministically by planting the suspected disturbance (one extra dial). The failure text must match the saved logs.
5. Fix the assumption, not the bound: accept until `RemoteAddr()` equals the dialed `LocalAddr()`, close strays. Then show: old test fails with the plant, fixed test passes with the plant, and N parallel runs of the fixed test under load have zero failures.

## 4. Report

State for each claim the command and its output line. Say which numbers are yours and which a worker reported in another worktree. Keep "cause unproven" in the report until step 2 or step 4 succeeds.

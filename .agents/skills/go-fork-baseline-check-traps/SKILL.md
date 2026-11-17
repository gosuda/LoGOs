---
name: go-fork-baseline-check-traps
description: "Use when checking whether a Go toolchain-fork test (testdir fixture, cmd/go script) passes on a base commit or worktree, or when bisecting such a failure: stale compiler binaries and slash-split -run filters give a false \"passes on base\"."
---

# Go fork baseline check traps

Use this before you call a failure in a Go toolchain fork (a tree whose `GOROOT` is the worktree) a regression, and before you trust a `git bisect` over it.

## Trap 1: `go test` does not rebuild the compiler

- `go test cmd/internal/testdir` and `go test cmd/go -run TestScript/...` run the installed `pkg/tool/*/compile` and `bin/go`. They do not rebuild them when compiler sources changed.
- A worktree that was checked out, rebased, or reset after its last build reports the behaviour of the old binary.
- Before every baseline or bisect step run, with the worktree's own env:
  `go install cmd/compile cmd/go`
- In a bisect script, return `125` (skip) when that install fails.
- A new worktree has no `bin/`. Build it with `./make.bash` and `GOROOT_BOOTSTRAP=<an already built worktree of the same fork>`. A system Go older than the fork's minimum bootstrap fails in `toolchain1` with undefined standard-library symbols.

## Trap 2: `-run` splits the pattern at every slash

- `-run 'Test/dir/(a/x|b/y)'` is split into `Test`, `dir`, `(a`, `x|b`, `y)`. It selects nothing useful and the package still prints `ok`.
- Subtest names that contain slashes (`Test/logos/compile/x.lgo`) are also split, so a plain path filter `-run 'Test/logos/compile/x'` works.
- Put alternation only inside one path element: `-run 'Test/logos/(run|compile)/const_for'`. For two files in different directories, run two commands.
- Prove the filter selected the test: add `-count=1 -v` and grep for `--- PASS: Test/<full name>` or `--- FAIL: Test/<full name>`. A bare `ok` is not evidence.

## Trap 3: bisect assumes the "good" end

- `git bisect start <bad> <good>` never tests `<good>`. If the base already fails, bisect names the first commit after it.
- Test the good end yourself, after `go install`, with the `-v` check from trap 2, before `git bisect run`.
- When bisect returns the first commit of the range, treat that as "base may be bad" and re-test the base.

## Report

State next to each baseline claim: the commit, that the toolchain was rebuilt at that commit, the exact `-run` filter, and the `--- PASS` or `--- FAIL` line for the named subtest.

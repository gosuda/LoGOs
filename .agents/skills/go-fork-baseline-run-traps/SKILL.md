---
name: go-fork-baseline-run-traps
description: "Use when checking whether a failing test in a Go toolchain fork (compiler, cmd/go, testdir fixtures) also fails on an older commit, or when bisecting such a failure: stale compiler binaries, -run patterns that select nothing, and an unverified good commit give false baselines."
---

# Go fork baseline run traps

Use this before you write "passes on the old tip", "regression from commit X", or "pre-existing" for a test in a Go toolchain fork checkout (GOROOT is the worktree).

## 1. Rebuild the tools in the baseline worktree first

- `go test cmd/internal/testdir` and `go test cmd/go -run TestScript/...` run the installed `pkg/tool/.../compile` and `bin/go`. `go test` does not rebuild them from source.
- A worktree that was checked out or moved without a rebuild tests an old compiler. Its `ok` proves nothing.
- Run `go install cmd/compile cmd/go` in that worktree, then the test with `-count=1`.
- `make.bash` needs a bootstrap of at least the fork's own version. If it prints "Building Go toolchain1 using" a system Go and fails on a missing std symbol, set `GOROOT_BOOTSTRAP` to another built worktree of the fork.

## 2. Prove the test ran

- `-run` splits the pattern at every `/`, then matches each piece against one level of the subtest name. A `/` inside parentheses breaks the pattern: `-run 'Test/logos/(compile/a|codegen/b).lgo'` selects nothing useful and still prints `ok`.
- Valid: one path per run (`-run 'Test/logos/compile/a'`), or alternation inside one level only (`-run 'Test/logos/run/(a|b)'`).
- Add `-v` and grep for `--- PASS: <full subtest name>` or `--- FAIL:`. An `ok` line without the subtest name is not evidence.
- Put this rule in every worker brief that names a `-run` filter.

## 3. Bisect only from a verified good commit

- `git bisect` trusts the good commit. If the old tip is also bad, it names the first commit after it.
- Before `git bisect start <bad> <good>`, run the bisect script once on `<good>` (after the rebuild) and see exit 0.
- The script must rebuild at each step: `go install cmd/compile cmd/go || exit 125`, then the single-path test.
- When direct `go tool compile -e` output is identical on both commits, the diagnostic set did not change; suspect the baseline, not the new commits.

## 4. Timing tests in parallel gates

- A cost-ratio test that fails only while several gates run in parallel is not a regression until it fails alone. Rerun it alone with `-count=3` on the same tip and report both outputs.

## 5. Lane gates miss cross-fixture consumers

- A lane that changes a checker contract and gates only fixtures matching its own name prefix can break other fixtures and harness tests that lower every fixture. After landing, run the full fixture gate, the script gate, and the compiler package tests before the next landing.
- Save each fully green tip as `git update-ref refs/wip/<branch>-greenN HEAD` so the next red run has a proven base.

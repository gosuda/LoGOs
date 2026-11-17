---
name: go-fork-false-green-run-filter-and-stale-compiler
description: "Use when a go test -run result in a Go source tree or Go fork is used as a baseline (\"passes on the old tip\", bisect good/bad): a slash inside a parenthesized -run pattern selects nothing, and testdir or script tests use the installed compiler binary, which can be stale."
---

# False green baselines in a Go fork: -run filters and stale compiler binaries

Two traps produced a wrong "passes on the old tip" claim and a confounded `git bisect` in one session. Check both before you trust any baseline or bisect verdict.

## 1. A `/` inside parentheses breaks the `-run` pattern

`go test -run` splits the pattern at every `/` first, then matches each piece against one level of the subtest name. Parentheses do not protect a slash.

- Wrong: `-run 'Test/logos/(compile/a|codegen/b).lgo'`. The pieces are `Test`, `logos`, `(compile`, `a|codegen`, `b).lgo`. No fixture is selected, unrelated top-level tests run, and the result is `ok`.
- Right: one path per command (`-run 'Test/logos/compile/a'`), or alternation inside one level only (`-run 'Test/logos/(run|compile)/const_for'`).
- A subtest name that itself contains slashes (testdir uses `logos/compile/x.lgo`) is also split at slashes, so a single full path works.

Proof that the test ran: add `-v` and grep for `--- PASS: <full subtest name>` or `=== RUN`. An `ok` line alone proves nothing. Put the same rule in every worker brief.

## 2. testdir and cmd/go script tests use the installed compiler

`go test cmd/internal/testdir` and `go test cmd/go -run TestScript/...` run the binaries under `$GOROOT/pkg/tool` and `$GOROOT/bin`. They do not rebuild `cmd/compile` when its sources change.

- After any checkout, cherry-pick, or edit: `go install cmd/compile cmd/go` first, then test.
- In a `git bisect run` script: rebuild on every step and `exit 125` when the build fails.
- A worktree that was last built at another commit gives results for that other commit.
- Do not build a worktree with a much older toolchain already in it: run `make.bash` with `GOROOT_BOOTSTRAP` set to a current fork build. The system Go can be too old (missing stdlib functions fail the bootstrap).

## 3. Bisect assumes the "good" end is good

`git bisect start <bad> <good>` never tests `<good>`. If the old tip already fails, bisect reports the first commit after it. Before bisecting, rebuild the old tip and run the exact single-path command there with `-v`.

## 4. Do not mix sources and binaries during a gate

While a gate or a sampling loop runs in a worktree:
- no cherry-pick followed by `go install` there;
- no second writer that runs `go install`.

A commit landed without a rebuild leaves sources ahead of the binary; record that state and rebuild before the next gate. Tell a worker in that worktree to hold builds until you send a go message, and to rebuild after you land commits under it.

## 5. Lane gates are narrower than the integration gate

A lane that gates only its own fixtures (for example `const*`) can break other consumers of the same contract. After each landing, run the full three gates on the integration tip yourself (compiler packages, `TestScript/<prefix>`, testdir `<prefix>`), and keep a ref on the last green tip (`git update-ref refs/wip/<branch>-greenN HEAD`).

## 6. Timing tests under parallel gates

A timing test that fails only when several gates run in parallel is not cleared by one isolated pass. Sample it interleaved on the old and new tips (same host load), keep each failure log, and compare rates before you call it load noise or a regression.

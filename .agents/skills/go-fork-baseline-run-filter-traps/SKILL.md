---
name: go-fork-baseline-run-filter-traps
description: "Use when comparing a Go toolchain fork test (testdir, cmd/go scripts) between two commits or worktrees, or bisecting one: a -run filter with a slash inside parentheses selects nothing, and a stale installed compiler gives a false baseline."
---

# Go fork baseline and run-filter traps

Use this before you claim "passes on the old tip" or trust a `git bisect run` result in a Go source tree (GOROOT is the checkout).

## 1. The `-run` pattern is split at every slash

- `go test -run` splits the pattern at `/`, including slashes inside parentheses. `-run 'Test/logos/(compile/a|codegen/b).lgo'` becomes the elements `Test`, `logos`, `(compile`, ... and selects none of the intended subtests. The run still prints `ok`.
- Subtest names that contain slashes (for example `logos/compile/a.lgo` under `Test`) are also split, so a single path works: `-run 'Test/logos/compile/a'`.
- Alternation is safe only inside one path element: `-run 'Test/logos/run/(a|b)'`.
- For two files in different directories, run two commands.
- Proof that the test ran: add `-v` and grep for `--- PASS: <full name>` or `--- FAIL: <full name>`. A bare `ok` proves nothing.

## 2. `go test` does not rebuild the installed compiler

- `cmd/internal/testdir` and `cmd/go` script tests use the binaries in `GOROOT/pkg/tool` and `GOROOT/bin`. After a checkout, cherry-pick, or bisect step these are stale.
- Run `go install cmd/compile cmd/go` in that GOROOT before every comparison run, and add `-count=1`.
- In a bisect script, make the install the first step and return 125 when it fails.

## 3. Confirm both ends before bisecting

- `git bisect start <bad> <good>` trusts the "good" end. If the good end is in fact bad, bisect reports the first commit after it as the culprit.
- Before bisecting, rebuild and run the exact test at the good end and at the bad end, with `-v`, and read the named subtest line.
- A result of "first commit in the range" is a signal to recheck the good end.

## 4. Separate type-check diagnostics from the harness

- To see what the compiler reports for an errorcheck fixture, run `go tool compile -p p -C -e -d=panic -o /dev/null <file>` with each toolchain and diff the output. Identical output on both sides means the regression is older than the range.

## 5. Bootstrap

- `make.bash` falls back to a system Go when `GOROOT_BOOTSTRAP` does not exist (for example a package-manager path that was upgraded). A too-old bootstrap fails with missing standard-library symbols. Use an already-built worktree of the same fork as `GOROOT_BOOTSTRAP`.

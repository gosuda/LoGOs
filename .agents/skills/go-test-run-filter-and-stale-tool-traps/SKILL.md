---
name: go-test-run-filter-and-stale-tool-traps
description: "Use before trusting a narrow go test -run result, a git bisect run built on one, or a \"passes on the old commit\" claim in a Go source tree or Go fork: slash-split -run patterns can select nothing or everything, and go test does not rebuild a stale cmd/compile."
---

# Go test -run filter and stale tool traps

Two traps make a narrow Go test run report `ok` while it proves nothing. Both hit a bisect and a "passes at the old tip" claim in one session.

## 1. The -run pattern splits at every slash

- `go test -run` splits the pattern at `/` first, then matches each piece against one subtest level. A `/` inside parentheses still splits.
- `-run 'Test/logos/(compile/a|codegen/b).lgo'` becomes the pieces `Test`, `logos`, `(compile`, `a|codegen`, `b).lgo`. It does not select the two files.
- Subtests whose names themselves contain slashes (for example `cmd/internal/testdir`, where one `t.Run` name is `logos/compile/a.lgo`) do not behave like nested levels. A deeper pattern can match nothing, or match every test of the first level.
- Result: the command prints `ok` in a few seconds and the target never ran, or the whole suite ran and an unrelated failure decides the result.

Check before you trust it:

1. Run once with `-v -count=1` and grep for the exact subtest name: `=== RUN` and `--- PASS` or `--- FAIL` must show it.
2. If the name does not appear, use a one-level filter that is known to work (for example `-run 'Test/logos'`) and grep the log for the target line.
3. Compare wall time with a known run of that test. A 25 s test that "passes" in 9 s did not run.

## 2. `go test` does not rebuild the compiler

- In a Go source tree used as GOROOT, `go test` and `go build` use the installed `pkg/tool/.../compile` and `bin/go`. They do not rebuild them when compiler sources change or when you check out another commit.
- A worktree that was built at an older commit keeps giving the old compiler's answer.
- Before any test that depends on compiler or `cmd/go` behavior: `go install cmd/compile cmd/go` in that tree, with the same env as the test.

## 3. `git bisect run` built on these

- The script must rebuild first and return 125 when the build fails: `go install cmd/compile cmd/go || exit 125`.
- The script must fail only for the target: run the suite with a filter proven by step 1, write the log, and `grep` for the target's `--- FAIL` line. Do not use the exit status of a run that may include other tests.
- Test the good commit and the bad commit with the script by hand before `git bisect run`. An untested "good" end makes the first commit after it look guilty.
- Bisect in a scratch worktree, or end with `git bisect reset` and a rebuild of the tip toolchain.

## 4. Cross-check a surprising result

- When a fixture "regressed", run the compiler directly on it at both commits (`go tool compile -p p -C -e -d=panic file`) and diff the diagnostics. Equal output at both commits means the test harness result, not the compiler, is what differs: recheck steps 1 and 2.
- State in the report which of these checks ran. A claim "passes at the old tip" needs the `-v` line for that subtest beside it.

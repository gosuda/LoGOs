---
name: go-fork-regression-baseline-traps
description: "Use before claiming a test passes on the old tip, bisecting, or blaming a commit in a Go toolchain fork (or any repo where tests run a built compiler): -run filters that select nothing, stale installed binaries, narrow lane gates, and load-coincident flakes."
---

# Go fork regression baseline traps

Use this when a gate on an integration branch goes red and you want to say "it passed before", bisect, or blame a commit. Each trap below produced a wrong conclusion in a real campaign.

## 1. A `-run` filter can select nothing and print `ok`

- `go test -run` splits the pattern at every `/` before it compiles the parts. A slash inside parentheses, as in `-run 'Test/logos/(compile/a|codegen/b).lgo'`, gives broken sub-patterns that match no subtest. The run prints `ok`.
- Rule: never put `/` inside a group. Run one path per `-run`, or put the alternation in one path element only: `-run 'Test/logos/run/(a|b)'`.
- Proof that the test ran: add `-v` and grep for `--- PASS: <full subtest name>`. A bare `ok` is not proof.
- A pattern element also matches as a substring of other names (`logos` matched `Test/escape_logos_pointee.go`), so an unrelated test can fail your "targeted" run.

## 2. The installed compiler can be stale

- Fixture tests run the compiler in `GOROOT/bin` and `pkg/tool`, not the sources. A worktree that was checked out, rebased, or cherry-picked without `go install cmd/compile cmd/go` tests old code.
- Before any baseline run or bisect step: `go install cmd/compile cmd/go` (add `std` when runtime or library sources differ). If the driver is a copy of `go` (for example `bin/logos`), refresh the copy too.
- A bisect script must rebuild at each step and return 125 when the build fails.

## 3. Check the old tip the same way as the new tip

- Run the full gate (same command, `-count=1`, `-v` to a log) on the old tip after a rebuild, then grep both logs for the failing name. A failure that also exists on the rebuilt old tip is not a regression of the integration; find its real first bad commit with `git log -- <file>` on the code the SPEC sentence names.

## 4. A lane's own gate is narrower than the integration gate

- A lane that changes a shared contract usually runs only fixtures with its own name prefix. After landing it, run the whole fixture, script, and package gates. Expect fallout in fixtures that exercised the old behaviour on purpose (for example run-time fault fixtures that a new static check now rejects).
- When shared source files feed a generator (in Go: `go/types` is generated from `cmd/compile/internal/types2`), run the generator check (`go test go/types -run TestGenerate`) after any lane that touches those files. Add a short-mode run over `go/...` and `cmd/compile/...` to the gate set; three targeted gates missed this.
- Hold cherry-picks and worker builds in a worktree while a gate runs there; otherwise the gate tests mixed source.

## 5. Intermittent failure that appears only on the new tip

Small samples mislead (0 of 52 against 4 of 55 was a coincidence). Before blaming a commit:

1. Diff what the program actually runs: lowered or generated source at both tips, then `go tool objdump -s '^main\.'` with addresses stripped and `go tool nm -size` on binaries built by both toolchains. Identical output means the compiler is not the cause.
2. List changed sources outside the front end (`git diff --stat old new -- src/runtime <backend dirs>`).
3. Read the test for an environment assumption. Example: a fixture that dials its own loopback listener and trusts the next `Accept` breaks when a foreign process connects first; every later round reads a closed connection and returns `EOF` early. Fix by accepting until `RemoteAddr` equals the dialed `LocalAddr`, without changing any bound.
4. Prove the mechanism by planting it (an extra dial per round): the old test fails with the same text, the fixed test passes. Then sample the fixed test (100+ runs under load).

## 6. Timing-ratio tests under parallel gates

A cost-ratio test that fails only when three gates run in parallel and passes alone with `-count=3` is load noise. Report both results; do not raise the bound.

---
name: go-fork-tip-comparison-traps
description: "Use when comparing a test or fixture between two commits or worktrees of a Go toolchain fork (old tip vs integration tip, git bisect of a testdir or script failure): stale compiler binaries, -run patterns split at slashes, and an unverified good base give false \"regression\" verdicts."
---

# Go fork tip comparison traps

Use this before you call a failing fixture a regression of an integration branch, and before you trust a `git bisect` result in a Go toolchain fork (a tree with `src/cmd/compile`, `test/`, `cmd/internal/testdir`).

## 1. Rebuild the tools in every tree you compare

- `go test cmd/internal/testdir` and `go test cmd/go -run TestScript/...` run the installed `pkg/tool/.../compile` and `bin/go`. They do not rebuild them from source.
- A worktree that was checked out or cherry-picked after its last build tests an old compiler. A "passes on the old tip" result from such a tree proves nothing.
- Before each comparison run, in that tree: `go install cmd/compile cmd/go`. In a bisect script, make it the first step and exit 125 when it fails.
- A new worktree needs `make.bash`. Set `GOROOT_BOOTSTRAP` to a built worktree of the same fork. A system Go that is one minor release older can fail in `toolchain1` (for example on a new `strings` function).

## 2. `-run` patterns are split at every slash

- `go test -run` splits the pattern at `/` first and then matches each element against one level of the test name. A subtest named `logos/compile/x.lgo` counts as three levels.
- A slash inside parentheses breaks the pattern: `-run 'Test/logos/(compile/a|codegen/b).lgo'` selects neither fixture and can still print `ok`.
- Write one path per run (`-run 'Test/logos/compile/a'`), or keep alternation inside one level (`-run 'Test/logos/(run|compile)/const_for'`).
- Prove the selection: add `-v` and check for `--- PASS: Test/<full name>` of the fixture. An `ok` line alone is not evidence that the fixture ran.
- Add `-count=1` so a cached result is not reported.

## 3. Verify the bisect endpoints

- `git bisect start <bad> <good>` trusts the good commit. When the base already fails, bisect names the first commit after it.
- Run the exact bisect script on the good commit and on the bad commit first. Continue only when the results differ.
- A result that names the first commit of the range is a signal to recheck the base, not a finding.

## 4. Separate a diagnostic's phase from the test verdict

- When two tips print the same compiler diagnostics for a fixture but the harness verdict differs, the selection or the binary is wrong (sections 1 and 2), not the compiler.
- Compile the fixture directly with the tree's own tool (`go tool compile -p p -C -e -o /dev/null file`) in both trees and diff the output before reading any source diff.

## 5. Timing fixtures under parallel gates

- Cost-ratio and wake-latency fixtures fail when several gates run at once on a loaded host.
- Do not label the failure as noise from one rerun. Run the fixture alone N times on the base and N times on the tip, at the same load, and compare the failure counts. Check for a landed commit that touches the same mechanism before closing it.
- With `-count=N` the testdir harness can lose its temporary `importcfg` between iterations; loop `-count=1` runs instead.

## 6. Do not run gates in a tree another writer is editing

- A gate that runs while a worker edits or a cherry-pick lands in the same worktree tests mixed source.
- Hold landings until the gate ends, or tell the worker to wait for an explicit go message before its first build. Rerun the worker's checks yourself on the final tree.

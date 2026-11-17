---
name: linter-driven-extraction-campaign
description: "Use when orchestrating parallel subagents to drive down complexity-linter findings (long functions, long-lived bindings, oversized files) by helper extraction and file splits in a Go or TypeScript repo."
---

# Linter-driven extraction campaign

Use this when many isolated subagents split functions and files to reduce complexity-linter findings. Each item below is a defect that occurred in a real campaign and the control that stops it.

## Slice size

- Give each worker at most 5 files and about 30 findings. A worker that owns a whole package tree (25+ files) runs past its request budget, is aborted, and loses all its work: an aborted isolated worker leaves no tree to salvage.
- Put a budget line in the brief: stop and report after about 150 tool calls, keep the tree compiling at every step.
- If a large worker is still running near its budget, message it to finish now and report.

## Naming rule in the brief

- Do not require "the new name MUST contain the parent function or test name" to avoid collisions. Workers glue the full parent name onto both ends and produce 60 to 100 character names. Hundreds of names then need a rename pass.
- Use instead: name by what the helper does in the package's vocabulary, at most about 32 characters, no `Test`, no repeated word, keep one scenario noun, grep the package before settling. Collisions between parallel workers show up as a compile error at merge.
- After each round, inventory added declarations (functions and types) against the base and flag length >= 36, repeated tokens, and `Test` inside the name.

## Defect classes to check on every merge

- `defer cancel()`, `defer server.Shutdown()`, or `defer listener.Close()` moved into an extracted helper that returns the live resource. The resource dies when the helper returns. Symptom: e2e tests fail in 0.01s with `context canceled` or `connection refused`. Grep added lines for `defer ` in helpers that return a resource.
- An assertion argument altered while moving (`len(x)` became `x`). `go vet` printf check catches it. A worker may report the vet error as "pre-existing": check the base before believing it.
- Unused imports after a file split. The worker's last compile check may predate its last edit.
- Renaming `err` to `fooErr` only to restart a binding span. That is gaming, not a fix: revert it.
- A lint fix for `nilerr` that tests the context before the error. It changes behavior when the call succeeded after cancellation (for example an accepted connection is now closed). Keep the form `if stopped(ctx, err) { return nil }` where the helper returns false for a nil error.
- Count assertion call sites per commit as a line multiset, old against new. Explain every lost line by a renamed counterpart.

## Linter conflicts to find before dispatch

Run the project's CI linters on one extracted file before fanning out.

- `goimports` adds an explicit import name when the package name differs from the last path element. A linter that asks you to drop that alias cannot be satisfied: the formatter restores it.
- A project linter that requires package-level sentinel errors conflicts with a linter that flags package-level variables and `"%w: %w"` messages.
- A flat-control-flow rule rejects `if x, err := f(); err != nil { return } else { use(x) }`, which workers write to shorten binding spans.
- Tell workers which rules stay and why, so they do not spend calls on them.

## Parent hygiene

- Never `git add -A` after building a `main` package: `go build ./cmd/x/wasm` writes a binary named after the directory into the working directory, and it gets committed. Build with `-o /dev/null`, or stage by path.
- Auto-commit subjects from the harness are unreliable (`feat(...)` on a pure refactor). Do not amend while workers are merging. At the end, squash-merge the final tree onto the publish base and recommit by package-disjoint path groups, with `go build ./... && go vet ./...` after each commit.
- One private `GOCACHE` per worker on tmpfs exhausts inodes (`no space left on device` while `df -h` shows free space; check `df -i`). Delete caches of finished workers as they land.
- Run gates in a separate clean worktree at a fixed commit, not in the tree workers merge into. A lint run in a tree with `node_modules` can flag vendored Go files.
- Run e2e suites alone. On a loaded host, a failing e2e test needs a repeat count on the unmodified base (`-count=12`) before it can be called unrelated: record the failure ratio and message for both trees.

## Review

- After each production merge, run a read-only reviewer per 5 to 10 files with an exit table request: for every exit of the old function, the returned values, what was closed or released, and the lock state. Ask explicitly about `defer` placement, named results read by deferred functions, state passed by value, and De Morgan rewrites (truth table).
- Ask workers to report mutation probes that survived. A survivor on verbatim-moved code marks a check no test protects: add an adversarial test in a new file, proven red under the mutation.

## Reporting

- State the cost with the result: lines added and removed, and the count of new functions and types. Extraction lowers findings and lengthens the code.

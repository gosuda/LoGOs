---
name: post-extraction-wrapper-sweep
description: "Use after a helper-extraction or function-splitting refactor (linter-driven or manual) in a Go repo, before publishing or when reviewers flag single-caller wrappers one push at a time: sweep and inline pure wrappers in one commit, and avoid the traps that break CI."
---

# Post-extraction wrapper sweep

A refactor that splits long functions to satisfy a complexity linter leaves small unexported helpers that only forward a call, store one field, or hold one boolean. Review bots then flag one per push, and each push restarts CI and the review. Sweep the whole class once, before publishing.

## 1. Find candidates

Candidates are functions that are new against the base, unexported, have exactly one use besides the definition, and have a short body.

- New against base: collect names from `git grep -h -E '^func ' <base> -- '*.go'` and exclude them.
- One caller: count whole-word occurrences of the name across all tracked `.go` files; exactly 2 (definition plus one call).
- Scan line by line (find `func ...{`, read until a line equal to `}`). Do not use one multi-line regex with nested repetition over whole files; it backtracks and times out.
- Use two passes: body of at most 5 lines, then 6 to 8 lines filtered to the shape `x, err := f(...)`, `if err != nil { return ... }`, `recv.field = x`, `return nil`. The second shape is what reviewers flag most and the first pass misses it.
- Look for byte-identical helpers with different names (for example one per subcommand). Merge them into one function with two callers instead of inlining.

## 2. Decide per helper

Inline when the helper only: forwards to one call; does one assignment or field store (with or without one error check); turns a boolean into a function choice that is turned back; holds one boolean expression; takes pointers to the caller's locals just to mutate them.

Keep when the helper: has its own loop, select, switch, or several branches; contains `defer` (inlining changes when it runs); is used as a goroutine body, deferred call, or callback; builds a value from several statements; or inlining would push the caller past the nesting limit.

Keep predicates that exist to satisfy a linter. In Go, `if err != nil && ctx.Err() != nil { return nil }` inline triggers `nilerr`; the extracted `stopped(ctx, err) bool` form does not. Run the repo linter after the sweep and restore any helper whose inline produces a new finding.

Keep a selector that picks between two real computations. Inlining it as "compute A, then overwrite with B if flag" adds avoidable work; restore the helper.

## 3. Execute

- Shard the candidate list by directory, one worker per shard, disjoint files, edit-only (no builds, no git). Give the inline and keep criteria verbatim and say "when in doubt, keep".
- Workers leave trailing blank lines at end of file after deleting the last function: run `gofmt -l .` and fix.
- Review the workers' diff for redundant code added during inlining (for example an `else { x = nil }` the base never had) and compare with the base form of the same function.
- Gates once, after all workers stop: `gofmt -l .`, vet, linter, cross-OS build if files have build tags, `go mod tidy` with no diff, then race tests on the touched trees.
- One commit, one push. State the reviewed count, the inlined count (count `^-func ` lines in the commit, do not add up worker reports), and why the rest stay.

## Traps seen

- An extracted helper that returns `(nil, nil)` after handling an error path (for example writing a 503) makes the caller dereference nil. When an extraction moves an early `return f()` out of the caller, check that the caller still exits. A quick sweep: grep the diff for `+\s*return nil, <call>(` and read each hit.
- A new test that imports an assertion library listed only as `// indirect` in `go.mod` passes locally and fails a CI step that runs `go mod tidy` and diffs `go.mod`. Check how sibling tests in the package assert before choosing, and run `go mod tidy` plus a `go.mod` diff before pushing.
- If CI does not start on a new head while other heads ran, check the host status page before assuming a workflow problem; do not push again just to retrigger.

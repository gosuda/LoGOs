---
name: tui-pty-rawtext-check-triage
description: 'Use when a TUI e2e PTY `waitFor(rawText.includes(...))` check times out while a file marker proves the component rendered: look for ratatui cell-diff fragmentation (pi-oxidized) rather than absence. Not for routine smoke runs, including plugin surfaces. Use `omp-tui-pty-smoke-verification`.'
---

# Triaging a raw-text PTY check timeout

A PTY-harness e2e check like `waitFor(rawText.includes("some screen text"))` times out after a UI layout change. A file-based marker (compat log, session file) proves the component did render. This is common in ratatui or cell-diff TUIs such as `pi-oxidized/scripts/verification/e2e-smoke.ts` and similar harnesses.

## Procedure

1. Baseline first: stash or checkout the pre-change commit, rebuild, and rerun the failing scenario once. If it fails there too, the failure is pre-existing, so stop.
2. Read the evidence dir, not the code. The harness usually saves `*.raw` PTY captures per run (for example `target/verification/e2e/run-*/`). Grep both the passing and failing run for the expected string.
3. Look for fragmentation, not absence. Strip escapes (`re.sub(r'\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07]*\x07|\x1b[=>]|\r', '', data)`) and inspect near the tail. A string like `"Verification"` arriving as `"Verfication"` (ordered characters with a few missing) is the signature. The renderer's cell diff skipped cells that coincidentally matched the previous frame's content on that row. The screen grid is correct, and only the byte stream lost contiguity.
4. Confirm the trigger: the change shifted a row or column so the new text lands on a row that previously held other content. Typical prior content is a typed command echo or an old status line.

## Fix at the source

1. Do not add a fuzzy or subsequence matcher to the test: tolerance loose enough for real dropout also passes wrong-tail needles. Make the product's structural paints deterministic instead.
2. Find the writer's existing full-row path by grepping for `Reanchor`, `set_full_row_region`, `commit_frame(root, true)`, or whatever resize or session-replace uses. It already passes the no-flicker gates.
3. Route the structural event (overlay open, dialog open) through it. Add a cause variant (for example `ReanchorCause::OverlayOpen`). Add a `pending_reanchor: Option<ReanchorCause>` field consumed by `paint_frame` (`self.pending_reanchor.take().map_or(Txn::Frame, Txn::Reanchor)`). Set it only on the open transition. Check whether an overlay slot for that key existed before the dispose or re-project, never on every update. Updates diff against the overlay's own previous frame correctly.
4. Keep the e2e check as a plain exact `includes`.

## Verify

1. Re-run clippy with `-D warnings` (watch `struct-bool-count` lints and prefer the `Option<Cause>` shape over a bool).
2. Re-run the release PTY no-flicker test (full-row frames must not introduce `CSI 2J/3J` clears).
3. Re-run the full e2e.
4. Grep the new run's `.raw` file to confirm the expected string is contiguous.

## Traps

- The difftastic diff driver hijacks `git diff` output. Use `git diff --no-ext-diff` when generating patches for `git apply`.
- Testing elapsed-time logic under `#[tokio::test(start_paused = true)]`: store `tokio::time::Instant` (paused-clock aware, identical to std in prod) and add the tokio dev-dependency feature `test-util`.

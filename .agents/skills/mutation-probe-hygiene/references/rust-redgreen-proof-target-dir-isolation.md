---
name: rust-redgreen-proof-target-dir-isolation
description: "Use when reproducing failing-first (base-red / fix-green) test evidence across git worktrees with cargo or nextest, or when a base proof run passes suspiciously fast. Not for ordinary single-checkout test runs."
---

Two checkouts that share one `CARGO_TARGET_DIR` serve each other's test binaries: cargo's artifact metadata hash excludes the workspace path, so the fingerprint can call the other tree's binary fresh. A base-red proof run then executes the FIX-built binary and reports false green. Observed twice in one campaign: a spurious base "pass" at 0.5s where the true red fails at 20.5s.

Recipe for any failing-first (base-red / fix-green) proof:

1. One target dir (and `TMPDIR`) per checkout, single-use for a proof. Name it after the checkout, e.g. `$HOME/.cache/btcrs-wt/<id>-base-target`. If another tree has ever built into it, `rm -rf` it first (regenerable cache) — never reuse it across worktrees.
2. Build the base checkout explicitly: `git worktree add --detach <base-dir> <base-sha>`, then apply only the test-side hunks: `git show <fix-sha> --no-ext-diff -- <test files> | git -C <base-dir> apply`. The `--no-ext-diff` flag is load-bearing when a `diff.external` (difftastic) is configured.
3. Run with an explicit manifest path instead of `cd`, and verify the checkout first: `git -C <base-dir> rev-parse HEAD` must print the base SHA. A broken `cd` hook (`error: command not found: __zsh_like_cd`) fails silently from the script's point of view and leaves every later command running in the previous directory — that produced a second false pass (the "patch does not apply" on a tree that already had the hunks was the tell). Attribute every run by content (which SHA the manifest path resolves to), never by assumption.
4. Expect the base run to FAIL with the defect's signature (timeout, panic, assertion) at a meaningful duration. A base run that passes in ~0.5s while the claim says ~20s is an artifact-cache or wrong-directory problem, not a passing base. Wipe the target dir and re-run before believing either direction.
5. Run the fix side in its own worktree and its own target dir; the pair counts only when both sides ran isolated.
6. After the proof, delete the scratch base worktree and both cache dirs; record the numbers (RCs, durations, failure strings) in the PR or report.

The same isolation rule applies to any cross-checkout build comparison (bisects, mutation cycles, before/after benches): shared target dirs make the comparison measure cache state, not code.

---
name: multi-round-pr-review-loop
description: "Repeatable loop for resolving bot review waves on stacked campaign PRs across two repos: triage per round, fix waves, staged replies, convergence checks."
---

# Multi-round PR review loop

Use when bot reviewers (gormes, codex, CodeQL) keep filing new review waves on campaign PRs after each push.

## Loop per round

1. Survey both PRs in ONE GraphQL call (aliases, reviewThreads with isResolved/isOutdated, headRefOid). REST fallback: `gh pr checks` for CI, `gh api repos/O/R/pulls/N/comments --paginate` for bodies.
2. Triage per PR with a full-tool agent (NOT scout: scouts lack `gh` and repo-write). Classify each fresh thread: FIXED-ALREADY (verify fix in tree, name landing commit), NEW-ACTIONABLE (file:line + scenario + fix shape), NOT-INTRODUCED, NOISE. Write the ledger to `<repo>/.outline/sdd/prN-review-triage-rN.md`.
3. Fix wave: one task_deep per PR in its own worktree off the PR head, fixes per the ledger's shapes, pinning tests, gates, commits per concern. Parent spot-gates (fmt/lint/focused race) before merging, since agent gate claims are evidence not proof.
4. Land: merge no-ff into the campaign branch, push, verify MERGEABLE.
5. Stage replies citing landing SHAs: every reply opens with a blockquote of the exact finding sentence. Group: fixed-this-round, fixed-earlier, refuted-with-evidence, design-lane-open. Stage in local:// files; NEVER post without explicit user approval of exact text.
6. Post after approval: replies via GraphQL `addPullRequestReviewThreadReply`, resolve via `resolveReviewThread` (input field is `threadId`, NOT `pullRequestReviewThreadId` — introspect if a mutation 404s). Verify posted content through the API.

## Key mechanics

- Re-anchored duplicates: bots refile fixed findings on each new head; the ledger maps anchor to landed commit so refiles collapse to "fixed in <sha>" replies.
- CI classification: `gh pr checks` + check-runs annotations; org required workflows (pr-title Conventional Commits lint, CodeQL languages) run from the default branch's tools, not the PR tree — a repo with zero JS source fatally fails CodeQL js (environmental, org config owns it).
- Windows/macOS compile failures: gate linux-only rustix symbols per call site (cfg(any(target_os="linux", target_os="android"))); ground windows-sys imports in the vendored registry source; local cross `cargo check` dies in tree-sitter C builds, so CI is the compile proof (say so, tier 2).
- Convergence: expect 2-4 rounds; later waves shrink to refiles plus genuine new findings on the newest code. Escalate with options when the count stops shrinking.

## Traps

- `resolvePullRequestReviewThread` does not exist; it is `resolveReviewThread` with `threadId`.
- Backticks in double-quoted `gh pr comment --body` execute as substitution; always `--body-file` and verify via API.
- The `cd` shell alias breaks in `&&` chains; use `cwd` param or `git -C`.
- Local:// paths are not real filesystem paths; read via the read device, write via the write device.
- Weave merge markers need line-surgery (the edit tool fails on their em-dash lines); after conflict resolution grep for residual `<<<<<<<` and rebuild top-level returns by keeping ours-then-theirs then de-duplicating by hand.

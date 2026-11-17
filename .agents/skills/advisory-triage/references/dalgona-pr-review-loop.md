---
name: dalgona-pr-review-loop
description: "Run the multi-round bot review-fix loop on gosuda/dalgona PRs: fetch threads, triage against the merged tree, dispatch fix waves, gate, commit, push, reply-and-resolve, and re-fetch until the post-push survey shows zero open threads."
---

# PR review-fix loop for the dalgona repository

Use when resolving bot review threads on gosuda/dalgona PRs (chatgpt-codex-connector, CodeQL, github-advanced-security), or running the same loop on a new PR there.

## Loop

1. Fetch open threads with the resolve scripts: `S=/home/alpha/.claude/plugins/cache/odin-marketplace/odin-git/2.1.5/skills/resolve/scripts; $S/get-pr-comments 119 gosuda/dalgona > /tmp/pr.json`. Reply takes stdin: `printf '%s' "body" | $S/reply-to-pr-thread PRRT_...` then `$S/resolve-pr-thread PRRT_...`. Reply first, resolve second.
2. Re-fetch ~60s after every push: the push itself triggers the next bot round on the new head. The loop is only closed when a post-push fetch shows 0 threads.
3. Fix waves: dispatch file-disjoint workers from the eval kernel workpool. Give each worker the ABSOLUTE worktree root and forbid all other roots, all git, and all cargo (three stray-edit incidents hit the main checkout through relative paths). Parent runs fmt, clippy `-D warnings --all-targets --all-features`, and the owning suites after every wave.
4. Commit one review round per commit, push `HEAD:feat/workspace-stabilization`, fast-forward the branch worktree with the explicit SHA (`git -C .../stabilization-commits merge --ff-only <sha>`), then reply with the SHA.

## Traps seen live

- The chained `git push ... && git -C stabilization-commits merge --ff-only HEAD` prints "Already up to date." for the local merge (wrong HEAD context) even when the push succeeded; the advisor repeatedly misreads this as a missed push. Proof: `git ls-remote upstream refs/heads/feat/workspace-stabilization` equals local HEAD, and "branchless: processing 1 update: remote branch" prints only on a successful push.
- Bot rounds review the PREVIOUS head: routing findings on lines the newest commit already fixed get "fixed at <sha>, your quote was from the earlier state" replies, not new edits. Check `outdated=` and diff the cited lines against HEAD before dispatching a fix.
- dalgona-gates PTY gates need the product binary: `cargo build --locked -p dalgona --bin dalgona` (no feature flag) in the worktree first; a stale binary makes ask/TUI gates fail with symptoms that look like routing bugs.
- `dal-agent` sandbox tests need `DAL_SANDBOX_HELPER=$PWD/target/debug/dalgon`; without it they fail closed with a build-hint error, not a code defect.
- oauth device-auth and port_mcp tests flake under full-suite parallelism (local listener contention); always rerun such failures isolated before classifying them as regressions.
- CodeQL default-setup alerts on this repo land almost entirely in test fixtures (fake credential asserts, SigV4 vectors); `.github/codeql.yml` at the repo root with `paths-ignore: ["**/tests.rs", "**/tests/**"]` routes the default setup away from them, and inline `// codeql[rust/cleartext-logging]` pragmas cover test asserts in production files.
- Edit-tool mishaps: never send `*** Find` without `*** Replace` (the tool replaces the closest block with the Find text and corrupts braces); watch for the LSP `unmatched }` diagnostic right after structural edits and repair from a fresh read.

## Verified ground rules for this repo

- Never stage or traverse `dalgona-private/`; survey with `git ls-files | grep -c '^dalgona-private/'` (0 tracked, 0 commits across all refs) when an advisor claims leakage.
- Workers with edit rights must get: absolute root, no git, no cargo, repo lint rules (no unsafe, no expect/unwrap outside tests, no new impl comments).
- Salvage gates now refuse: textconv/ext-diff (via diff flags), assume-unchanged/skip-worktree (ls-files -v), and clean filters (check-attr) — keep that ordering when touching `salvage_open_worktrees`.

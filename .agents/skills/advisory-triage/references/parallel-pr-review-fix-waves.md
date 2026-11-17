---
name: parallel-pr-review-fix-waves
description: "Run a parallel fix-wave round over a bot-reviewed PR: fetch threads, triage, dispatch file-disjoint fix workers under absolute-root constraints, gate, commit, push, reply via stdin scripts, and re-fetch for the next round."
---

# Parallel PR review-fix waves

Use when a bot reviewer (codex-connector, CodeRabbit, CodeQL) opens a batch of review threads on a PR and the fixes are file-disjoint. One wave per bot round; repeat until a post-push fetch shows zero open threads.

## Procedure

1. **Fetch threads.** `get-pr-comments <PR> <owner/repo>` (scripts at `~/.claude/plugins/cache/odin-marketplace/odin-git/<ver>/skills/resolve/scripts/`). List id/path/author/outdated. Bots review the *previous* head: check whether each cited line still exists at the current head before triaging — findings on already-restructured code get "fixed at <earlier sha>" replies, not new edits.

2. **Triage every thread** against the tree before dispatching: read the cited lines, classify fix / decline-with-citation / already-fixed / duplicate (CodeQL re-opens the same finding per push — reply with the prior disposition).

3. **Dispatch one fix wave.** `workpool(name="fixwave-N")`, one item per finding, each item fully self-contained:
   - State the **absolute worktree root** and forbid touching any other checkout (three stray-edit incidents came from relative paths landing in sibling checktrees).
   - Forbid git/cargo/build/test in workers: parent owns all gates and commits.
   - Include the failure evidence (assert line, screen dump, error text), the contract facts, and repo lint rules (no expect/unwrap in impl code, no new comments, minimal edits).
   - Adjacent same-package tests count as the finding's scope; cross-file callers are a handoff note back to the parent.

4. **Parent gates once per wave:** `cargo fmt --all && cargo clippy --workspace --all-targets --all-features --locked -- -D warnings` (catches worker integration errors: boxed locals, collapsible ifs, let-else, too-many-lines). Then run the suites the wave touched, serially per package (`--lib` cannot repeat across packages).

5. **Commit + push + reply + resolve.** One commit per round naming the round's findings. Reply via **stdin** (`printf '%s' "body" | reply-to-pr-thread <id>`), then resolve; check each reply returned the mutation JSON. Reply cites the round's sha and the verification run.

6. **Re-fetch after the push** (bots run async; wait ~60s). Each push triggers the next round — expect rounds to recur on your own fix commits. Loop.

## Hard-won facts

- The merge worktree's gates run `dalgona` product binaries the parent must rebuild (`cargo build -p dalgona --bin dalgona`, no feature flags) or gates fail on a stale binary — check the binary's mtime against the fix commit before re-diagnosing a "still failing" TUI gate.
- `git push ... && git -C <other-worktree> merge --ff-only HEAD` resolves HEAD in the *other* worktree — pass the explicit sha to the ff step; the "Already up to date." line is that local step, not the push.
- Test-only edits still trip clippy `too_many_lines` on oversized test fns — split helpers out.
- Worker "reverted my stray edit" claims are verified, not trusted: `git hash-object <file>` vs the frozen tree's blob for that path, and `git write-tree` vs the preserved index tree for the main checkout.

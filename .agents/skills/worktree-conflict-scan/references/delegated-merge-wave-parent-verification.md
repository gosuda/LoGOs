---
name: delegated-merge-wave-parent-verification
description: "Use after fanning out subagents to merge upstream main into multiple PR branches: parent-owned gates, conflict-survival audit, identity guard, and duplicate-definition sweep before pushing. Not for a single conflict or a plain rebase."
---

Delegated merge resolvers report success while leaving the tree red. Treat every resolver claim as a hypothesis and gate in the parent.

## Procedure

1. **Inventory before fan-out.** Compute the real conflict set with `git merge-tree --write-tree --name-only <main> origin/<branch>` per branch. Never trust a PR body, a previous plan, or an earlier conflict list. Main moves during a campaign, so re-inventory before each wave.

2. **Pin one upstream SHA per wave.** Resolvers that finish on an older main leave the branch conflicting with today's main even after a clean local merge. Write the exact SHA into every brief and require `git merge-base --is-ancestor <sha> HEAD` as an acceptance condition.

3. **One resolver per worktree, absolute paths, no shared checkout.** Isolated worktrees per branch. Forbid push, rebase, reset, and branch switch. The parent owns every push.

4. **Read both intents before choosing a side.** For each unmerged path read `:1:`, `:2:`, `:3:`. State both intents. A resolver that takes "theirs" wholesale silently deletes branch fixes, and the merge still commits cleanly.

5. **Gate every merge in the parent.** A clean marker scan proves nothing about compilation. Run `cargo check --workspace --all-targets --locked` in the parent after the resolver commits. Sequential, one worktree at a time, when build directories are shared.

6. **Expect the auto-merge defect class.** Merges routinely leave duplicate definitions (`const`/`fn` defined twice from two sides), a dropped `use` whose call survived, and dead helpers whose only caller was removed. All three compile-fail or trip strict Clippy. Fix them as their own commit, then re-gate.

7. **Audit conflict survival, not just markers.** Choose a handful of branch-owned fixes and grep the post-merge blobs for their exact markers. When a resolver answered "theirs", the marker is the only proof the branch behavior still exists.

8. **Guard commit identity.** Subagents sometimes commit with `git -c user.name=...`. Audit `git log -1 --format='%an <%ae> | %cn <%ce>'` in every worktree before pushing. Amend unpushed commits with `--reset-author`; never pass per-command identity.

9. **Push fast-forward only.** Fetch the remote branch, require it is an ancestor of HEAD, then `git push origin HEAD:refs/heads/<branch>`. Never force.

10. **Re-inventory after the wave.** Confirm with fresh `merge-tree` runs against current main. A branch that was clean before a resolver's own commits may not be clean after.

## Traps

- **Worktree reads during an active merge are contaminated.** A read-only triage agent pointed at a worktree mid-merge reports pre-merge code and rejects valid findings. Read `git show origin/<branch>:<path>` instead, or wait for the merge to commit.
- **A worker with no shell falls back to the stale root checkout** and reports a "stale fix" that is already pushed. Require the PR diff or the remote blob as evidence.
- **Stale resolver tips outlive their work.** A resolver whose first parent is an old PR head merges nothing useful. Compare the merge's first parent to the live remote head before accepting.
- **Delegated resolvers keep writing after yielding.** Snapshot `git status --porcelain` twice before staging, and stage explicit paths, never `git add -A`.

## Done

Every live branch merges cleanly against the pinned main, its workspace check exits 0, every pushed commit carries the global identity, and a survival audit names the branch markers that still exist.

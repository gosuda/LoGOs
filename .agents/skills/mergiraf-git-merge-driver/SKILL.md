---
name: mergiraf-git-merge-driver
description: "Use when the task is one of the Git history and commit hygiene procedures: Procedure commits, splits, rebases, rewrites, recovers, or reconciles git history and worktrees. Read the matching references/<slug>.md for the situation detail."
---

# Mergiraf Git merge driver

Two operations share one driver command (`mergiraf merge --git %O %A %B -s %S -x %X -y %Y -p %P -l %L`): installing a permanent global merge driver, and running one one-shot merge without leaving repo-local config behind. Git has no global `merge.default` driver key. A custom merge driver is only selected through attributes. The gitconfig `[merge "mergiraf"]` section defines the command but does not activate it by itself.

## Procedure

1. Read the current global gitconfig and any existing global attributes file.
2. Ensure the gitconfig has the driver definition:
   ```ini
   [merge "mergiraf"]
       name = mergiraf
       driver = mergiraf merge --git %O %A %B -s %S -x %X -y %Y -p %P -l %L
   ```
3. Set or confirm the attributes file location:
   ```ini
   [core]
       attributesFile = /home/<user>/.config/git/attributes
   ```
   Git's default is usually `$XDG_CONFIG_HOME/git/attributes` or `$HOME/.config/git/attributes`, but make it explicit when the user wants the setup visible.
4. Generate supported attribute mappings from the installed Mergiraf with `mergiraf languages --gitattributes`, and put the output in the configured global attributes file with a small header comment. Re-run that command when Mergiraf is updated and treat the output as the source of truth rather than hand-maintaining a stale list. If the command is unavailable, fall back to the Mergiraf supported-languages page and record that the list must be regenerated once Mergiraf is installed.
5. Scope the attributes to Mergiraf-supported formats instead of a `* merge=mergiraf` catch-all, unless the user explicitly wants all files. For a one-shot merge, prefer `.git/info/attributes` over touching the repo's checked-in `.gitattributes`.
6. Preserve user identity, credential helpers, and tool-owned sections. Preserve existing diff and pager tools unless the user asks to rationalize them. Keep WHY-comments while tightening them. Add safe defaults only when requested, such as `init.defaultBranch = main`, `pull.ff = only`, `commit.verbose = true`, or `fetch.writeCommitGraph = true`.
7. Preserve `merge.conflictStyle = zdiff3` for human-facing built-in and file-driver conflicts under conservative cleanup. Mergiraf as a custom driver can still be selected with global `zdiff3`, so verify instead of changing conflict style reflexively.
8. Verify after the last edit:
   ```bash
   git config --global --get core.attributesfile
   git config --global --get merge.mergiraf.driver
   git check-attr merge -- path/to/supported.rs
   git check-attr merge -- path/to/unsupported.txt
   ```
   For end-to-end selection, create a temporary repo with a supported file type, run a merge under `GIT_TRACE=1`, and confirm stderr contains `mergiraf merge --git`.

## One-shot merge

1. Check the preconditions. The worktree must be clean and the target remote ref fetched, for example with `git fetch upstream`. Confirm `mergiraf --version` succeeds. Inspect `.gitattributes` for existing merge drivers that must be preserved, especially changelog union rules.
2. Back up `.git/info/attributes` if it exists.
3. Write a temporary `.git/info/attributes`, keeping more-specific existing drivers after the catch-all so they override it:
   ```gitattributes
   * merge=mergiraf
   packages/*/CHANGELOG.md merge=union
   ```
4. Run the merge with a command-local driver, not permanent config:
   ```sh
   GIT_MERGE_AUTOEDIT=no git \
     -c merge.mergiraf.name=mergiraf \
     -c merge.mergiraf.driver='mergiraf merge --git %O %A %B -s %S -x %X -y %Y -p %P -l %L' \
     merge upstream/main
   ```
5. If conflicts remain, inspect `git ls-files -u`. Use `mergiraf solve <file>` only on conflicted files where supported, then complete the merge normally. If Git reports `Merge made by the 'ort' strategy` with no conflicts, Mergiraf was available as a merge driver but may not have needed to resolve anything.
6. Restore the original `.git/info/attributes` if one existed, remove the temporary file when none existed, and remove the backup.
7. Verify with `git ls-files -u`, `git status --short --branch --untracked-files=all`, and `git log -1 --oneline --decorate`.

## Rules

- Do not leave repo-local merge-driver attributes or config behind unless the user explicitly asked to configure Mergiraf permanently. A one-shot merge uses `git -c merge.mergiraf.driver=...` command-local config.
- Prefer a global attributes file scoped to supported formats over a catch-all unless the user explicitly wants all files.

## Sources

- Mergiraf usage: https://mergiraf.org/usage.html
- Mergiraf supported languages: https://mergiraf.org/languages.html
- Git attributes: https://git-scm.com/docs/gitattributes
- Git config: https://git-scm.com/docs/git-config

## Verify

`git check-attr merge -- <supported-file>` reports `merge: mergiraf`, `git check-attr merge -- <unsupported-file>` reports `merge: unspecified`, and a one-shot merge leaves `git config --local --list` free of merge-driver keys afterward.

## Absorbed situations

- skill://mergiraf-git-merge-driver/references/audit-restack-hunks-against-real-base.md (references/audit-restack-hunks-against-real-base.md): Use when cherry-picking or rebasing a lane built on a synthetic/stub base onto its real base and a conflict appears, or when a restacked lane's tests fail on be
- skill://mergiraf-git-merge-driver/references/blocked-protected-main-push-recovery.md (references/blocked-protected-main-push-recovery.md): Use when a user-authorized protected-main force-with-lease rewrite is blocked by the coding-agent push guard: rebuild the stack, prove tree equivalence, publish
- skill://mergiraf-git-merge-driver/references/commit-from-readonly-checkout.md (references/commit-from-readonly-checkout.md): Use when a jailed checkout blocks the commit: permission denied on index.lock under .git/modules, or a clean tree hides on-disk edits. Clone the checkout aside,
- skill://mergiraf-git-merge-driver/references/complete-claude-submodule-publish.md (references/complete-claude-submodule-publish.md): Use when the parent `~/.claude` gitlinks are stale after pushing an ODIN submodule. Finish the publish by bumping them, because the parent still resolves to the
- skill://mergiraf-git-merge-driver/references/dirty-worktree-index-commit-discipline.md (references/dirty-worktree-index-commit-discipline.md): Commit only your hunks in a dirty worktree with foreign staged files, or split one large staged diff into ordered atomic commits"
---

# Dirty-Tree Index-Only C
- skill://mergiraf-git-merge-driver/references/git-submodule-worktree-local-fetch.md (references/git-submodule-worktree-local-fetch.md): Use when a git worktree submodule update fails with `did not contain <sha>` or `not our ref` because the needed commit exists only locally in `.git/modules`: fe
- skill://mergiraf-git-merge-driver/references/headless-git-partial-staging.md (references/headless-git-partial-staging.md): Use when staging hunks for atomic commits without a TTY: git add -p from a response file for separable hunks, the save, reduce, stash, restore split for interle
- skill://mergiraf-git-merge-driver/references/omp-worktree-clone-recursion-recovery.md (references/omp-worktree-clone-recursion-recovery.md): Use when omp rewrites git worktree add into a clone that recurses through nested worktrees, times out, or leaves no .git marker."
---

# Recover a recursive wor
- skill://mergiraf-git-merge-driver/references/orphan-clone-recovery-and-pr-publish.md (references/orphan-clone-recovery-and-pr-publish.md): Use when recovering commits stranded on a detached HEAD in a sibling clone whose remote is the real GitHub, and publishing a divergent lane as a PR: salvage doc
- skill://mergiraf-git-merge-driver/references/prompt-stack-parent-checkout-care.md (references/prompt-stack-parent-checkout-care.md): Use when the parent checkout of the ODIN prompt-stack submodule has stray writes or git fails there with EACCES. Covers the no-.git restore and worktree routing
- skill://mergiraf-git-merge-driver/references/rebase-branches-onto-released-upstream.md (references/rebase-branches-onto-released-upstream.md): Use when rebasing PR branches onto an upstream that cut a release, so a new CHANGELOG version header silently nests pending bullets under the released section: 
- skill://mergiraf-git-merge-driver/references/rebuild-branch-past-oversized-blob.md (references/rebuild-branch-past-oversized-blob.md): Use when a git push is rejected by a pre-receive hook for an oversized blob, or when rebuilding a pull request branch whose history holds a large generated arti
- skill://mergiraf-git-merge-driver/references/reconcile-concurrent-author-push.md (references/reconcile-concurrent-author-push.md): Use when `git push` is rejected because the PR author or a bot already pushed fixes for the findings being repaired: diff finding-by-finding, drop redundant com
- skill://mergiraf-git-merge-driver/references/reconcile-rebuilt-lanes-with-equivalence-gate.md (references/reconcile-rebuilt-lanes-with-equivalence-gate.md): Use when a concurrent writer rebuilds or restacks branches under an active lane and the local work must be reconciled, dropped, or pushed: classify-first reconc
- skill://mergiraf-git-merge-driver/references/recover-clobbered-concurrent-push.md (references/recover-clobbered-concurrent-push.md): Use after a force/lease push from a stale local base overwrites another writer's newer commits, or before any push onto a branch a concurrent writer may have mo
- skill://mergiraf-git-merge-driver/references/restore-parked-wip-after-rebase.md (references/restore-parked-wip-after-rebase.md): Use when unstaged WIP was stashed to rebase or force-push a published PR branch and must be restored afterward: verify the changelog hunk landed correctly, move
- skill://mergiraf-git-merge-driver/references/rewrite-git-commit-identity.md (references/rewrite-git-commit-identity.md): Use when commits on pull request branches carry the wrong author or committer identity, such as a bot author or a stale user.name, and trees, messages, and date
- skill://mergiraf-git-merge-driver/references/safe-wave-patch-integration.md (references/safe-wave-patch-integration.md): Use when integrating multi-worker edits from one git checkout into atomic commits, or when git diff output looks like difft and git apply fails with 'No valid p
- skill://mergiraf-git-merge-driver/references/shared-index-worker-commit-race.md (references/shared-index-worker-commit-race.md): Use when delegating implementation steps to subagents that commit to the same git index or branch as the parent: serialize commits to one writer, watch for a wo
- skill://mergiraf-git-merge-driver/references/split-commits-by-hunk-under-boot-guards.md (references/split-commits-by-hunk-under-boot-guards.md): Use when several unrelated concerns land in one file and must become atomic commits, especially when a boot-time cross-registry guard forces two distant edits i
- skill://mergiraf-git-merge-driver/references/split-hunks-past-external-diff.md (references/split-hunks-past-external-diff.md): Split one file's mixed mechanisms into separate commits when diff.external (difftastic) hides real hunks; regenerate with --no-ext-diff and stage per-mechanism 
- skill://mergiraf-git-merge-driver/references/split-mixed-commit-entangled-hunks.md (references/split-mixed-commit-entangled-hunks.md): Split an already-committed mixed blob into atomic commits when repair hunks are entangled with bulk renames inside the same files; hunk-staging and git split fa
- skill://mergiraf-git-merge-driver/references/strip-unrelated-files-from-open-pr.md (references/strip-unrelated-files-from-open-pr.md): Use when a reviewer asks to drop unrelated files (benches, instrumentation, scratch tooling) from an open PR whose branch co-mingles them with the real change: 
- skill://mergiraf-git-merge-driver/references/worktree-agent-collision-recovery.md (references/worktree-agent-collision-recovery.md): Use when a shared git worktree is contaminated or work is lost: a rogue or resumed writer edited it, an unexplained reset orphaned commits, a dead-wave plan nev
- skill://mergiraf-git-merge-driver/references/worktree-force-with-lease-origin-ref.md (references/worktree-force-with-lease-origin-ref.md): Use when `git push --force-with-lease` from a git worktree is rejected as stale info because `origin/<branch>` was never fetched in that worktree: fetch the for

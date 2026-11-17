---
name: dirty-worktree-index-commit-discipline
description: "Commit only your hunks in a dirty worktree with foreign staged files, or split one large staged diff into ordered atomic commits"
---

# Dirty-Tree Index-Only Commits

Use when you must commit your own hunks from a worktree whose index already holds foreign pre-staged files, or whose worktree files mix your edits with foreign uncommitted edits in the same files. Also use when one large staged diff must become an ordered series of atomic commits.

## Never do

- `git commit -- <paths>`: takes the whole worktree file and bypasses the staged index. This is how foreign hunks get swept into your commit.
- Trusting `git diff --stat` under difft/difftastic: it hides `@@` hunks. Always audit with `git diff --no-ext-diff` and `git show --no-ext-diff`.
- `git restore --staged .` on an index you did not build: it discards someone else's staging decisions. Unstage only exact paths you proved private.

## Safe flow

1. Record the index first: `git ls-files --stage -z -- <paths>` (mode, blob, stage per path) to a durable artifact. Hash any file you will unstage.
2. Unstage only proven private or scratch paths: `git restore --staged -- <exact paths>`. Verify file bytes are unchanged and every remaining index entry is identical to the record.
3. For shared files, stage only your hunks: build a patch for your hunks alone (prefer `git diff HEAD -- <file>`, delete foreign `@@` blocks, `git apply --cached --recount`), then `git apply --cached`.
4. Commit with NO pathspec: plain `git commit -F <msgfile>`.
5. Hunk-audit the result before push: `git show --stat --oneline HEAD` plus full `git show --no-ext-diff -- <files> | grep '^@@'`.
6. Restore the foreign staged set immediately (e.g. `git add` the known foreign paths, or `update-index --index-info` from recorded blob SHAs when the tree commit orphaned them).

## Split one staged diff into N ordered commits (target-tree method)

Proven on a 226-file diff split into 27 commits with zero drift.

1. Stage every public change, then `git write-tree` -> TARGET. Save TARGET and BASE (`HEAD`) to a recovery artifact; `git read-tree TARGET` restores the full staged state at any point.
2. Check the commit plan offline first: every public path is assigned exactly once, and every file split across commits is completed by a later commit's whole-file add.
3. `git read-tree BASE` (index only; the worktree stays untouched).
4. For each commit in order:
   - Partial file: take `git diff --full-index BASE TARGET -- <file>`, keep the header plus the hunks selected by their old-start line number, then `git apply --cached`. Hunks are relative to BASE, so select them only before any later whole-file add of that file.
   - Whole files: `git add -A -- <paths>` (worktree equals TARGET for these files).
   - `git commit -q -F <msgfile>`.
5. Verify `git diff HEAD TARGET` is empty and `git status` shows only the intended private leftovers.

Union-find over "units sharing a path" shows which planned units are truly separable; merge units that share many files rather than hand-splitting dozens of hunks.

## Before publishing

Scan the added lines, changed paths, commit messages, and PR body with the repository's own private-content denylist (read it from the gate test that enforces it). Do not scan with a partial list of names you remember.

## Stale-blob marker

- If recovery re-stages a blob that predates your commit (e.g. restored from an orphaned tree), record its SHA in the session notebook as MUST-NOT-BLIND-COMMIT: committing it on top would revert your fix. Reconcile, never blind-commit.
- Verify restored state with `git diff --cached --stat HEAD` against the recorded staged set.

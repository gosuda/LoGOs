---
name: verify-plan-not-already-upstream
description: 'Use when about to execute an approved plan on a shared or forked repo, to verify the upstream base is current and the planned work is not already merged or in an open pull request. Not for duplicate checks before filing an issue. Use duplicate-search-before-defect-investigation.'
---

# Verify a plan is not already implemented upstream

An approved plan is a snapshot. Between planning and execution, upstream may have merged the exact work, or the local default branch may simply be behind. Executing blind produces duplicate issues and duplicate pull requests against a maintainer's merged work, so run this check before the first edit.

## Procedure

1. Resolve the true upstream base. Never trust the plan's stated base SHA, and never trust a checked-out local branch:
   ```bash
   git remote -v                      # know which remote is canonical
   git fetch <upstream> <base>
   git rev-parse --short <upstream>/<base> main FETCH_HEAD
   ```
2. Compare both directions, which is the step most often skipped:
   ```bash
   git log --oneline main..<upstream>/<base>   # upstream has, local does not -> behind
   git log --oneline <upstream>/<base>..main   # local has, upstream does not
   ```

   A non-empty first list means the plan's anchors, line numbers, and file contents are stale. Re-read every file to touch after checking out the true base. Squash-merge subjects carry pull request numbers, so upstream subjects showing higher numbers than the local tip mean the local side is behind.
3. Search upstream for the work itself. Grep the incoming commits by feature keyword, then confirm in the tree:
   ```bash
   git log --oneline main..<upstream>/<base> | grep -i '<feature>'
   git grep -n '<distinctive-identifier>' <upstream>/<base> -- <likely paths>
   gh pr list    --repo <owner>/<repo> --state all --search '<feature>'
   gh issue list --repo <owner>/<repo> --state all --search '<feature>'
   ```

   Include closed items, because the work may be in flight rather than merged.
4. Branch from the verified base:
   ```bash
   git checkout -b <branch> <upstream>/<base>
   ```
5. Decide, then state the outcome plainly:

| Finding | Action |
|---|---|
| Work fully merged | Stop. Do not execute. Report the merge commit and pull request number. |
| Work partly merged | Gap-analyse plan deliverables against the merged commit, and deliver only the remainder. |
| Work in an open pull request | Stop, and propose collaborating on that pull request instead of competing. |
| Nothing upstream | Proceed from the verified base. |

Never silently execute a superseded plan, and never silently shrink it either. Name exactly which deliverables survive and why.

## Gap analysis

- Enumerate the plan's deliverables and mark each covered, partial, or missing against the merged commit, citing real code.
- `git show <sha> --stat` is authoritative for the file set, and a plan's recollection of it is not.
- The residue is usually small, real, and worth shipping on its own. Verify it is genuinely user-visible before building it.

## Traps

- `origin` is not necessarily upstream. On a fork the convention is `origin` for the fork and `upstream` for the canonical repo. Confirm with `gh repo view <owner>/<fork> --json parent`.
- A named repo that does not resolve, with `gh repo view` answering `Could not resolve to a Repository`, is surfaced with the exact error. Get the org confirmed rather than guessing or acting on an unexecutable target.

## Verify

Both direction lists were read, the forge search ran with `--state all`, and the decision-table row was stated with its evidence before the first edit.

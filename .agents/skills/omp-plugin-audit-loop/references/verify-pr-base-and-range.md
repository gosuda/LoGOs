---
name: verify-pr-base-and-range
description: 'Use when opening or retargeting a pull request, after force-pushing one, or when its diff shows far more commits and files than authored: prove the base and compare range are correct and rebuild the branch when cut from the wrong base. Not for deciding merge readiness. Use verify-merge-gates-stacked-prs.'
---

# Verify PR base and range

A pull request opened against the wrong base is not a labeling mistake. It carries every commit separating the two branches and buries the change. Flipping the base cannot fix it, because the branch itself has to be rebuilt.

## Procedure

1. Resolve the base before branching, from where the work belongs. `origin/HEAD` and `gh repo view --json defaultBranchRef` report the configured default pointer. That pointer is not evidence about where the change should land, because repos routinely park it on a long-running feature branch:
   ```bash
   git remote -v
   git rev-parse --abbrev-ref origin/HEAD
   gh repo view <owner/repo> --json defaultBranchRef --jq '.defaultBranchRef.name'
   git log --oneline -20 --merges origin/main
   gh pr list --state merged --limit 10 --json number,baseRefName,title
   ```

   Decide from merge history: the branch recent feature pull requests merge into is the base. When the default-branch pointer and the merge history disagree, ask the user rather than guess, because a wrong guess costs a full rebuild.
2. Establish whether the candidate bases are related:
   ```bash
   git merge-base --is-ancestor origin/main origin/<other> && echo related || echo SEPARATE_LINEAGES
   ```

   Separate lineages are the trap: the bases are not ancestors of one another, and picking the wrong one inflates the diff by their entire divergence. `--base` cannot be flipped between them.
3. Cut the branch from the resolved base:
   ```bash
   git fetch --no-tags origin <base>
   git log origin/<base>..HEAD --oneline
   git checkout -b <branch> origin/<base>
   ```

   The `git log` line lists unpushed commits on local `<base>`. Ask before carrying them.
4. Prove the range before opening:
   ```bash
   test "$(git merge-base HEAD origin/<base>)" = "$(git rev-parse origin/<base>)" && echo MERGE_BASE_OK
   git rev-list --count origin/<base>..HEAD
   git diff --name-only origin/<base>...HEAD | wc -l
   ```

   The merge base must equal the base tip, the commit count must equal the authored count, and the file count must match.
5. Prove it again after opening, from the compare API. The pull request object's `commits` and `changed_files` lag, and a stale read looks identical to a polluted range. They can report stale values for minutes after a push. A closed pull request is frozen at its old SHA forever:
   ```bash
   gh api "repos/<owner/repo>/compare/$(git rev-parse origin/<base>)...$(git rev-parse HEAD)" \
     --jq '{ahead:.ahead_by, behind:.behind_by, files:(.files|length)}'
   gh api repos/<owner/repo>/git/ref/heads/<branch> --jq .object.sha
   ```

   `ahead` must equal the commit count, `behind` must be 0, and `files` must equal the authored file count. The ref endpoint gives the real branch tip. When `gh pr view` disagrees, believe the compare endpoint and re-poll the pull request.
6. Rebuild when the range is already polluted. Flipping `--base` does not help, because the branch is built on the wrong base and `gh pr edit --base` alone never repairs it. Take the safety ref before the rebase starts:
   ```bash
   git branch safety/pre-rebase-<name> HEAD
   git rebase --onto origin/<correct-base> origin/<wrong-base> HEAD
   ```

   Rebase onto the right base is the default repair. Rebuild from the original base-correct commits instead when the conflict resolutions are base-specific. Resolutions tailored to one base silently revert configuration the other base deliberately changed, such as validator counts, thresholds, or model constants. Branch from those commits and port later improvements forward as fresh edits. The original commits survive a force-push in the object store:
   ```bash
   git cat-file -t <old-sha>
   git rev-list --count origin/<base>..<old-sha>
   test "$(git merge-base <old-sha> origin/<base>)" = "$(git rev-parse origin/<base>)" && echo CLEAN
   git checkout -b <new-branch> <old-sha>
   ```
7. Re-run gates on the new base before pushing. A rebuilt or rebased branch sits on different code, and prior green results do not carry. Suite size, required env vars, and formatter output can all differ between bases. Re-run lint, format check, type check, the full suite, and any behavioral checks.

## Traps

- A safety ref created during a conflicted rebase captures the partially-rebased detached HEAD, not the original work. Take the ref while still on the branch, or rely on the pre-push SHA and reflog. A forgotten pre-rebase tip usually survives in the object store. Run `git cat-file -t <sha>` on the old head from the push output, then verify it with the step-4 checks before reuse.
- Force-pushing a rebased branch can make GitHub auto-close the pull request, and `gh pr reopen` may fail permanently with `Could not open the pull request`. Recovery is a replacement pull request, linked from the closed one:
  ```bash
  gh pr create --title "<title>" --body-file <file> --base <base> --head <branch>
  gh pr comment <old> --body-file <note>    # link the replacement
  gh pr close <old>                         # close takes --comment, NOT --body-file
  ```

  Closing a superseded pull request takes two commands: `gh pr close --body-file <f>` is not a valid flag combination, and it exits 0 without closing and without commenting. Comment first, then close, and confirm with `gh pr list --state all` rather than trusting exit codes. Never leave the closed pull request unexplained.
- Prefer a follow-up commit over `--amend` plus force-push while a pull request is open. When a rebase is unavoidable, expect to recreate the pull request and budget for it.
- Conflicts against a diverged base are real merge decisions: each side may hold intentional configuration the other lacks. Resolve per-hunk against the target base's semantics, and never take one side wholesale to clear the conflict.

## Verify

- Base chosen from merge history, with the lineage relationship between candidate bases checked
- Merge base equals the base tip, commit and file counts match the authored set
- Compare API reports `behind == 0` and the expected `ahead`
- After any force-push, the pull request is re-queried for `state`, and the head SHA matches local HEAD

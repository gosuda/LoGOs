---
name: published-history-rewrite-preflight
description: "Use before proposing or planning a rewrite of published git history (author identity fix, force push to a default branch, or rebasing a published PR branch onto a moved base): the read-only facts to collect first, and the backup and verification steps for the rewrite itself."
---

# Published history rewrite preflight

Collect these facts read-only BEFORE you describe the cost of a rewrite to the user. A guessed blast radius ("breaks about 40 branches") was wrong in practice: only the default branch held the commits, and a repository ruleset blocked the force push for everyone.

## Facts to collect

1. **Range.** First affected commit and its parent: `git rev-list --reverse --author='<name>' <tip> | head -1`. Count every commit that gets a new hash (`git rev-list --count <first>^..<tip>`), including merges and commits by other authors after the first one.
2. **Who holds the commits.** Fetch all heads, then `git branch -r --contains <first>` and `git tag --contains <first>`. Count open PRs (`gh pr list --state open --json number --jq length`), PRs stacked on the branch (`gh pr list --state open --base <branch>`), and forks (`gh api repos/<o>/<r> --jq .forks_count`). Merged PRs keep old commits through `refs/pull/<N>/head`, so old links still resolve.
3. **Server-side blockers.** Check BOTH mechanisms:
   - Classic protection: `gh api repos/<o>/<r>/branches/<branch>/protection` (404 means none of this kind only).
   - Rulesets: `gh api repos/<o>/<r>/rulesets`, then each `rulesets/<id>` for `enforcement`, `conditions.ref_name.include`, `rules[].type`, and `bypass_actors`. A `non_fast_forward` rule with an empty bypass list blocks force pushes for every account; `pull_request` and `merge_queue` rules block direct pushes. Rulesets often name only the default branch, `dev` and `main`; a PR branch is then unprotected, but read the include list to know.
   Changing a ruleset is a repository settings change: it is the owner's act, never the agent's.
4. **Tooling and rule conflicts.** `command -v git-filter-repo`. Without it, and with rules that forbid `--author`, `GIT_AUTHOR_*`, and `GIT_COMMITTER_*`, a `git commit-tree` recreation gives every commit today's date and the current identity, so a merge commit by another author loses its author. Say so; let the user choose the tool or the exception.
5. **Signatures.** `git log --format=%G? <range>`; a rewrite drops them.
6. **Dependent local work.** Any unpushed line on top of the old tip must be rebuilt on the new one.

## Reporting

- State counts from the commands, not estimates.
- Offer non-destructive alternatives beside the rewrite: leave as is; `.mailmap` (fixes `git log` and `git shortlog`, not the host's attribution); merging the base into the branch instead of rebasing.
- A rewrite needs the user's explicit confirmation of the exact shape: a backup ref first, then `git push --force-with-lease=<branch>:<old-tip>`. An explicit user request such as "rebase PR N onto dev" fixes the shape; state the old tip and the lease in the report.

## Rebasing a published PR branch onto a moved base

1. Record the literal old tip SHA. Make the backup a TAG (`git tag backup/<name> <old-sha>`) or a ref the rebase cannot touch. With `rebase.updateRefs` or `--update-refs`, `git rebase` moves every local branch that points at a commit in the rebased range, including a backup branch, and prints `Updated the following refs`. Re-check with `git rev-parse <backup>` after the rebase and reset it to the literal SHA if it moved.
2. Prove the rebase changed nothing but the base. Run `git range-diff <old-base>..<old-sha> <new-base>..HEAD` with the LITERAL old SHA (never the backup branch name if it may have moved): every row must be `=`. Then compare `diff <(git diff <old-base> <old-sha>) <(git diff <new-base> HEAD)`: empty output means the PR diff is identical. `git diff --stat <old-sha> HEAD` lists exactly the new base's own changes.
3. Run the gate that the new base fixes or could break (for example the stale Lean extraction check) on the rebased head. Do not rerun source tests when the diff proves no source file differs.
4. Check that the remote tip still equals the old SHA and the base has not moved, then push with `--force-with-lease=refs/heads/<branch>:<old-sha> origin <new-sha>:refs/heads/<branch>`.
5. Read back the PR: head OID, state, commit count, and review-thread state. Rebased lines turn `isOutdated` on resolved threads; new reviewer comments arrive within minutes and belong to the next batch.

## Shell pitfall seen while collecting

A persistent shell keeps `set -euo pipefail` from an earlier command. A later multi-command fact pipeline then stops at the first non-zero exit (for example a 404 from `gh api`, or a `diff` that finds differences) and silently omits the remaining output. Start read-only fact pipelines with `set +e`.

---
name: followup-pr-after-mid-review-merge
description: "Use when a review fix is committed locally but the target PR was merged before the push, or in any repeated push loop on a PR under a standing grant; check PR state before each push, move the fix to a follow-up PR and close the old thread."
---

# Follow-up PR after a mid-review merge

Use this when a fix for a review thread is ready locally and the PR it targets is now merged. Also use the Detect step before every push in a long review-fix loop.

## Detect

- Before any push, run `gh pr view <N> --json state,mergedAt,mergeCommit,headRefOid`. Do this before each push of a loop, not only the first. A user can merge the PR while CI or a local gate runs.
- `state == MERGED` means a push to the old head branch lands nowhere useful. Do not push there.
- A merge ends a standing grant for that PR ("fix, push, reply and resolve until green"). Every later outward write needs a new ask.
- Compare the PR head with the head you last pushed. A different OID means someone added commits before the merge. Name them in the report.
- A quick tell without a state call: `gh run list --branch <head-branch>` shows no new run after your push, and the PR `headRefOid` did not move.

## If you already pushed after the merge

1. Stop all outward writes.
2. State what landed: the range, the branch, and that the commit is in no PR and not in the default branch.
3. Ask the user with a conservative default (leave it). Offer: leave, follow-up PR, or a revert commit on the old branch. A timed-out ask is a no.

## Move the fix

1. `git fetch --no-tags origin refs/heads/<default>:refs/remotes/origin/<default>`. Use the full refspec. The short form `origin main:refs/remotes/origin/main` can fail when the tracking ref does not exist yet.
2. `git switch -c <fix-branch> origin/<default>`.
3. `git cherry-pick <tested-sha>`.
4. Prove tree identity with `git diff <tested-sha> <new-sha>`. Empty output means the full-gate evidence on the tested commit still applies. Rerun the targeted package tests on the new commit.
   - When the default branch did not move before the merge, `git diff <merged-pr-head> origin/<default>` is also empty, so the cherry-pick gives the same tree as the tested commit.
5. Confirm that the new branch does not exist on the remote: `git ls-remote --heads origin <fix-branch>` must be empty.

## Approve and write

- Use one preview with the exact refspec push, `gh pr create --base <default> --head <fix-branch>`, the full body file, and the reply text for the old thread (`Fixed in #<new> (<short-sha>).`). Then resolve.
- The body links the old review comment URL and says that it arrived after the merge.
- Right before you write, check again: local HEAD, the remote default tip, and that no PR exists for the head branch.
- After the writes, read back the PR body with `gh pr view --json body`, read back the reply body, check `isResolved: true` on the resolve, and run the old-PR census.
- Set the upstream: fetch the new branch, then `git branch --set-upstream-to`. Check that `git rev-list --left-right --count origin/<fix-branch>...HEAD` prints `0 0`.

## CI on the follow-up PR

- A job shown as `fail` in `gh pr checks` can be a job that never started. Check `gh api repos/<owner>/<repo>/actions/jobs/<id> --jq '.conclusion, (.steps|length)'` and `gh api repos/<owner>/<repo>/check-runs/<id>/annotations`. `cancelled` with 0 steps and "The job was not acquired by Runner of type hosted" is a runner capacity failure and says nothing about the code.
- A rerun (`gh run rerun <run> --failed`) is an outward write. Ask first, run it once.

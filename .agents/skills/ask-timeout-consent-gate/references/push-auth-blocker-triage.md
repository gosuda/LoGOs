---
name: push-auth-blocker-triage
description: "Use when a git push in this harness fails on authentication or repo permissions across ~/.omp/agent (GitLab), the ODIN claude clone (GitHub), or ~/.codex. Classifies the blocker per repo and names the one user-side command that clears it, instead of retrying or swapping tokens."
---

# Triage a blocked push

Pushes from this harness fail on three independent axes. Diagnose each before
retrying anything: a retry never changes credentials, and a second attempt
tripped a `glab` credential-helper error again on 2026-10-18 with no new evidence.

## Procedure

1. Run `git -C <repo> remote -v` and `git -C <repo> rev-list --left-right --count origin/main...main`. A repo with **no remote** cannot be pushed at all; stop there and report.
2. Run `git push origin main` once. Capture the exact remote line; it names the axis.
3. Classify:
   - `glab auth git-credential: "<op>" is an invalid operation` followed by `HTTP Basic: Access denied`: the GitLab helper fails before releasing the token. User fix is `glab auth login --hostname gitlab.com`. On 2026-10-18 `glab auth status` also failed to write `~/.config/glab-cli/.config.yml` (permission denied under the write jail), which is a second, unrelated symptom of the same broken helper.
   - `Permission to <owner>/<repo>.git denied to <account>` with HTTP 403: the cached `gh` account has no push right on that repo. Check `gh auth status` for the active account. User fix is `gh auth login` as an account with write access, or naming a fork.
   - `could not read Username` or a timeout: no credential for that host at all.
4. Never work around a 403 or a helper error by rotating, pooling, or substituting a token, by repointing `origin` at a fork the user did not name, or by force-pushing. Report the blocker with its verbatim error and the one command that clears it.

## Traps

- The clone under `.outline/worktree/` can carry `origin` pointing at a **local path** (for example `/home/alpha/.codex`). That is a sync target, not a host remote: pushing there moves refs inside the checkout and leaves the working tree untouched, so the live file stays stale. Treat it as "no remote" and name the missing URL as an open question.
- Commits authored under one identity and pushed under a cached `gh` account with a different login fail on repo permission, not on identity. Reading the error as an identity problem sends the fix to the wrong place.
- Write-jail denials alias an auth failure when they hit a credential config file. `EACCES` on a config path is the jail; a remote `403` is not.
- Confirm the branch is actually ahead before blaming auth: `rev-list --count origin/main..main` of 0 means there was nothing to push.

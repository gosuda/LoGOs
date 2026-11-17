---
name: triage-disappeared-pr-and-worktree
description: Use when a resumed PR review returns 404 and its previous worktree is missing; distinguish unavailable review targets from surviving commits and assess uncommitted-work risk without mutation.
---

# Triage a disappeared PR and worktree

Use when a review continuation cannot fetch an earlier PR or find its source checkout.

## Read-only procedure

1. Fetch the exact owner/repository/PR through the review helper and the REST PR endpoint. Record errors, not a zero-open verdict.
2. Check the repository endpoint and active authentication. A public repository returning successfully while its PR returns 404 does not establish an authentication failure. Do not repair credentials or switch accounts without authorization.
3. Enumerate all-state PRs with adequate pagination and search the exact prior head branch. Do not select an unrelated PR as a substitute.
4. Check the exact remote branch with `git ls-remote <remote> refs/heads/<branch>`. GitHub may serve commits whose branches no longer exist. A successful commit-SHA lookup is not proof of a surviving branch.
5. Check the actual checkout path and `git worktree list --porcelain`. An absent directory can leave a registered, prunable worktree. Do not prune or reconstruct it automatically.
6. If uncommitted work may be affected, inspect root status, bounded reflogs, and stash path inventories. Compare candidate recovery content with the recorded edits before claiming preservation. A stash containing the same file is only partial evidence.
7. Keep unrelated dirty state and retained objects intact. Do not run pruning, garbage collection, resets, stash application, replacement pushes, or PR recreation as part of diagnosis.
8. Save a canonical report with current target availability, branch refs, checkout availability, recovery evidence, and the exact missing prerequisite. Mark older checkout and verification claims as historical in the session index.

## Verdicts

- Missing PR with no replacement: review handling is blocked pending an accessible target. Do not claim current threads are resolved from an older fetch.
- Missing checkout with uncommitted edits: report the edits as **at risk; recovery unverified** unless exact evidence establishes preservation or loss.
- Surviving branch with missing PR: source history may remain available, but review threads are still unavailable.

Finish reachable read-only checks before reporting the block. Request a replacement review URL or restored access only after tools cannot establish a usable target.

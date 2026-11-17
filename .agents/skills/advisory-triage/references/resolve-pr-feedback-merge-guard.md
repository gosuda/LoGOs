---
name: resolve-pr-feedback-merge-guard
description: 'Use when guarding resolve-pr-feedback runs against merged PRs: check merge state before fixing, route stranded fixes to a follow-up PR.'
---

Use before judging or fixing any threads returned by the resolve-pr-feedback fetch scripts. The fetch scripts list unresolved threads even on a MERGED pull request, so a fix cycle against the old base is wasted work.

1. Merge-state check first: `gh pr view <number> --json state,headRefName,baseRefName,mergedAt,headRefOid`. If `state` is `MERGED`, do not apply fixes to the old branch.
2. Inventory read-only: run the fetch script with `bash` (the scripts are bash scripts; `node` fails with a SyntaxError): `bash <skill-dir>/scripts/get-pr-comments <number>`.
3. Route before fixing: ask the user to choose follow-up PR with fixes only, combined follow-up, replies only, or drop. Never push to the deleted head branch: it recreates the dead branch. If that happens, delete it again with `git push origin --delete <branch>` and confirm absence via `git ls-remote`.
4. Follow-up PR shape: rebase the fix commit onto current `origin/main`, re-run the project gate on the rebased tree, push a new branch, open the PR with `gh pr create`, then post per-thread replies quoting each finding and resolve handled threads; leave `needs-human` threads open and untouched.
5. Verify: re-fetch the original PR and confirm the open set is exactly the intentionally open threads.

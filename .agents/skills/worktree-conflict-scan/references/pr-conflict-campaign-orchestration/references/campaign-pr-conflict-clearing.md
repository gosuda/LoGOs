---
name: campaign-pr-conflict-clearing
description: "Use when every open PR on a GitHub repo (a stacked campaign included) must end conflict-free: survey the PR graph in one query, fan out one workpool item per PR bottom-up per dependency chain with the conflict-families contract, and handle concurrent merges, fork PRs, and lease pushes. Not for one PR's in-progress rebase: use resolve-merge-conflicts."
---

Use when every open PR in a GitHub repo (typically a stacked campaign) must end conflict-free, especially while merges land concurrently. Fans out one workpool item per PR, resolves conflicts per the shared contract, gates, and lease-pushes.

## Survey (inline first)

- One `gh pr list --repo O/R --state open --limit 100 --json number,headRefName,baseRefName,mergeable` query; never per-PR `gh pr view` loops. Filter `CONFLICTING` + `UNKNOWN`; `MERGEABLE` is out of scope.
- Build the dependency chains from `(headRefName, baseRefName)` pairs. Conflict fixes are strictly bottom-up per chain: a dependent's fix is wasted work if its base still moves. Independent chains run in parallel.

## Worker contract (per PR item)

- Skills first (mandatory reads): `resolve-merge-conflicts`, `stack-restack-conflict-families`, `decomplexify-restack-drift-repairs`. They own the three conflict families, the `conflict://<N>` write protocol (`@ours`/`@theirs`/`@base`/`@both`), the copied-parent anchoring rule, and the denied-lint repairs.
- Intents before hunks: `git log` both sides plus `gh pr view <N> --json title,body,commits`. Keep both intents when they fit; when they compete, pick the side matching the PR's stated goal and record the discarded intent in the report and the rewritten commit body.
- Fresh detached worktree per PR, absolute paths, never the main checkout. Rebase `--onto origin/<base> <boundary>` where the boundary is the lane's own root parent: `git log --oneline origin/<base>..HEAD` must equal the PR's own commits (`gh pr view --json commits`); if a sibling lane's subject starts replaying, abort and re-anchor.
- Drift repairs go in as `git commit --fixup=<owner>` folded via `GIT_SEQUENCE_EDITOR=: git rebase -i --autosquash` into the owning commit; never a sweep commit; `git status` clean before autosquash.
- Gates after the rebase returns (never same parallel block), raw exit codes, no pipe masking: formatter check, the repo's clippy gate (covers per-crate feature profiles bare `cargo clippy` misses), tests scoped to touched crates. Then `--force-with-lease=refs/heads/<branch>:$(git ls-remote origin refs/heads/<branch> | cut -f1)`; never bare `--force`; on lease rejection stop and report.
- Skip rule: poll `gh pr view <N> --json mergeable` past UNKNOWN; `MERGEABLE` → report NO-CONFLICT, touch nothing. Deterministic truth is the rebase: a head replayed onto the base tip always merges clean.

## Live-topology rules (concurrent merges)

- Base branch deleted mid-flight (a stack tool merged it and deletes merged base branches) → rebase onto the PR's retargeted base (`gh pr view <N> --json baseRefName`), never resurrect the deleted branch.
- PR reports MERGED/CLOSED → conclude NO-OP with evidence; never merge, close, retarget, or comment on any PR.
- Before pushing, verify the base's remote SHA matches the one the rebase used; if it moved, redo the rebase and re-gate.

## Fork PRs

Head lives on a fork: `gh pr view <N> --json headRepository,headRepositoryOwner,maintainerCanModify`. Do not push a same-named branch to origin (it will not update the PR). `maintainerCanModify` true → lease-push to the fork remote; false → resolve locally only and yield BLOCKED-FORK with the per-hunk report and local resolution SHA.

## Orchestration

- Loop-until-dry: one workpool per phase; push a dependent's item only after its base settles; re-survey after every push. Circuit breaker: a wave below its success threshold stops the workflow for rediagnosis instead of burning the rest.
- Reports are evidence, not truth: verify pushed SHAs (`gh pr view --json headRefOid`), re-poll the whole conflict set yourself, and check worktrees for `*.orig`/`*.rej` litter before closing.

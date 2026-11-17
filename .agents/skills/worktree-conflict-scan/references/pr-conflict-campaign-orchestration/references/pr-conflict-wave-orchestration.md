---
name: pr-conflict-wave-orchestration
description: "Use when many open PRs on one repo report merge conflicts (or a stacked-PR graph must be cleared to zero-CONFLICTING) and the work fans out to parallel subagent workers while a third party merges or retargets PRs concurrently. Covers chain eligibility, live-topology worker rules, fork-PR pushes, worker-death salvage, and the loop-until-dry proof."
---

# PR conflict wave orchestration

Clear every open PR of merge conflicts by fanning rebase-resolve-gate-push work to
parallel workers, bottom-up through the PR dependency chains, while a third party
(user tooling, merge queue) merges and retargets PRs under you.

## 1. Scout inline before spawning

One `gh pr list --state open --limit 100 --json number,headRefName,baseRefName,mergeable`
gives the whole graph. Build chains from `(head -> base)` pairs; a chain root is a PR
whose base is `main` or a branch with no open PR. Note `UNKNOWN` mergeable verdicts are
GitHub recompute lag, not evidence — the rebase attempt is the deterministic test.

## 2. Eligibility and waves

A PR is eligible when (a) its base branch is settled — no in-flight item below it will
force-push it — and (b) it reports CONFLICTING (or UNKNOWN stale after its base moved).
Dispatch chain roots first; as each result lands, dispatch the next eligible position
(loop until dry). A PR that reports MERGEABLE after its base moved needs nothing; never
rewrite a clean branch just to tidy SHAs. Expect one redo when a base moves again after
a dependent already pushed; bounded by actual flips.

## 3. Worker brief essentials (self-contained items)

Workers never see the conversation. Every item carries:
- Anchoring: the lane's own commit range from `gh pr view <N> --json commits`; merge-base
  is wrong when the branch carries copied/synthetic parents (it sweeps 100+ sibling
  commits) — re-anchor at the copied-parent boundary; abort if a foreign subject replays.
- Resolution discipline: three-way reasoning per hunk (`:1:`/`:2:`/`:3:`), both sides'
  intents from commit messages and the PR body, no invented behavior; prefer the harness
  `conflict://<N>` write protocol (`@ours`/`@theirs`/`@base`/`@both`); `git diff --check`
  after every stop (negative grep can miss markers); delete `*.orig`/`*.rej` before
  `rebase --continue` (it commits litter).
- rerere is not trusted: it silently replays resolutions and can clobber a file wholesale.
  Audit every auto-resolved stop with three-way diffs.
- Drift repairs fold into the commit that owns the code (`--fixup` + autosquash), never a
  sweep commit; `cargo fmt` reflows fold the same way; never autosquash with a dirty tree.
- Gates after the rebase returns (never in the same parallel block): `scripts/ci-pr.sh fmt`,
  `scripts/ci-pr.sh clippy` (covers per-crate feature profiles bare clippy misses),
  `cargo nextest run` on touched crates. Raw exit codes; never mask with a pipe.
- Push: `git ls-remote origin refs/heads/<branch>` read first, then
  `git push --force-with-lease=refs/heads/<branch>:<that-sha> origin HEAD:refs/heads/<branch>`.
  Never bare `--force`; a rejected lease stops the item.
- Build env where the host writes to a /tmp tmpfs quota: prefix every cargo call with
  `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR CARGO_TARGET_DIR=... TMPDIR=...`.

## 4. Live-topology rules (third party merges concurrently)

Include verbatim in every item:
- Base branch disappears mid-flight -> rebase onto the PR's retargeted base
  (`gh pr view <N> --json baseRefName`; GitHub auto-retargets, a stack tool may retarget
  to the surviving ancestor).
- PR reports MERGED/CLOSED -> conclude NO-OP with evidence; never resurrect or recreate a
  deleted branch (a lease-push would create a stale ref on a landed PR).
- Before pushing, re-verify the base tip equals the SHA the rebase used; if it moved,
  redo the rebase and re-gate.
- Never merge, close, retarget, or comment on any PR; the wave only pushes branches.

## 5. Fork PRs

Check `gh pr view <N> --json headRepository,headRepositoryOwner,maintainerCanModify`.
A fork head is NOT on origin: pushing a same-named origin branch does not update the PR.
If `maintainerCanModify` is true, lease-push to the fork remote
(`git push --force-with-lease=refs/heads/<branch>:<fork-sha> https://github.com/<owner>/<repo>.git HEAD:<branch>`),
credentials verified with an ls-remote first. If false, resolve locally and report
BLOCKED-FORK with the per-hunk record and local SHA. Never push fork work to origin.

## 6. Shell and eval traps

- A zsh `cd` wrapper function exported into the shared shell breaks a script's internal
  `cd` and silently retargets rebases into the main checkout. Use `git -C <path>`, absolute
  paths, tool cwd, or `bash -c 'unset -f cd; ...'`. Verify the main checkout after any
  suspected leak: `status --porcelain` plus rebase/apply state dirs.
- An untracked file in the main checkout can make a stray rebase abort "safely" — that is
  luck, not design; verify and clean up regardless.
- In eval item strings, braces inside f-strings must be doubled (`{{...}}`) or the cell
  dies with NameError before the pool is created.

## 7. Worker-death salvage (provider quota walls)

Long workers die mid-run on model quota (402 insufficient credits, 429 rate limits).
The worktree state survives. Choose by liveness: a live idle agent -> `hub` send to resume
(it holds full context); wakes failing (a different model role may be exhausted) or dead
agent -> finish in the parent (run the remaining gate, do the push) or dispatch one fresh
worker briefed to resume from the preserved worktree and read the dead worker's transcript
(`history://<id>`) for the prior analysis. Before editing `modelRoles` in
`~/.omp/agent/config.yml`, probe candidates live (`omp -p --model=<m> ...`); if the probe
harness itself stalls, demote only providers with observed failure signatures, promote
nothing, and disclose the edit. Tell the user about any config change.

## 8. Proof and closure

Pool output is evidence, not truth: the parent re-surveys `gh pr list --json mergeable`
after every wave and verifies each worker's pushed `headRefOid` matches its claim. A
rebase onto the base's current tip makes `merge(base, head')` trivially clean, so
non-CONFLICTING after push is guaranteed; a lingering UNKNOWN is recompute lag. Close
when the survey is dry: zero CONFLICTING among open PRs, per-hunk reports retained, and
any PR a third party merged is recorded with its merge SHA. Report the per-file
resolutions, drifted-line re-anchors, gate exit codes, and every named deviation.

---
name: pr-conflict-wave-live-merges
description: "Use when resolving merge conflicts across many stacked PRs while a concurrent tool merges, deletes branches, and retargets them mid-wave: live-topology dispatch rules, fork-PR push protocol, provider-quota worker salvage with preserved worktrees, the parent proof pass that catches inverted drift repairs, and the ENOSPC cache sweep. Not for a single in-progress merge/rebase stop: use resolve-merge-conflicts. Not for review-thread waves: use parallel-multi-pr-review-resolution."
---

# PR conflict wave under live merges

A multi-PR merge-conflict wave races a concurrent merge tool (stack merge,
merge queue). Branches die, PRs retarget, and verdicts flap while workers run.
The wave converges only under explicit live-topology rules and a parent proof
pass.

## Live-topology rules (every worker item)

- Base branch deleted mid-flight (its PR merged): rebase onto the PR's NEW
  base (`gh pr view <N> --json baseRefName` — GitHub auto-retargets, usually
  to the surviving ancestor or main). Never resurrect a deleted ref.
- PR reports MERGED/CLOSED: conclude NO-OP with evidence (merge SHA, parents);
  a lease-push would create a stale ref on a landed PR.
- Before every push: `git ls-remote origin refs/heads/<base>` must equal the
  SHA the rebase used; if it moved, redo the rebase and re-gate first.
- Never merge, close, retarget, or comment on any PR. Fixes and pushes only.

## Chain dispatch (loop-until-dry)

- One worktree per PR at `origin/<branch>`, absolute paths, `git -C` only.
- Bottom-up per chain: a dependent dispatches only after its base settles.
  Push one item per settled base into a long-lived workpool; workers self-skip
  (report NO-CONFLICT) when `gh pr view --json mergeable` says MERGEABLE.
- GitHub's verdict flaps CONFLICTING/UNKNOWN/MERGEABLE while recomputing and
  under concurrent force-push load. Ground truth: the rebase stop set, and
  `merge-base --is-ancestor <base> <head>` (a head containing its base is
  conflict-free by construction). UNKNOWN that persists proves nothing.
- A merge conflict resolved by a push flips the dependents' verdicts seconds
  later; re-survey after each wave and push the newly eligible items.

## Fork PRs (head on another owner's repo)

- `gh pr view <N> --json headRepository,headRepositoryOwner,maintainerCanModify`
  before any fetch. The branch is absent from origin — that is not a deletion.
- maintainerCanModify true: resolve locally, lease-push to the FORK:
  `git push --force-with-lease=refs/heads/<ref>:<fork-sha> https://github.com/<owner>/<repo>.git HEAD:<ref>`
  after an `ls-remote` credential check. Otherwise resolve locally and return
  BLOCKED-FORK with the per-hunk report and local resolution SHA.
- Never push a same-named branch to origin: it does not update the PR.

## Worker salvage (provider-quota deaths)

- Subagents die mid-run on provider 402/429 walls. Their worktrees survive
  with committed or stopped-rebase state; the transcript holds the analysis.
- Resume the same agent via hub send (it keeps full context) or finish the
  mechanical remainder parent-side (gate + push) — cheaper than re-dispatch.
- Wake messages ride a different model role than task agents and can fail
  while workers run fine; a failed wake is not a dead worker.
- Wall-resilient item contracts accept PARTIAL results: the exact stop
  (number + commit subject), what is staged, and the composition plan. Each
  resume round then advances a long rebase for real.
- Never `git checkout`/`restore` to undo a mutation probe on a tree holding
  uncommitted work: it resets to HEAD and destroys it. Re-apply the inverse
  edit or `cp` backups.

## Parent proof pass (the workers' reports are evidence, not truth)

- Re-survey mergeable states and compare `gh headRefOid` to every pushed SHA.
- Before accepting a drift repair's DIRECTION, read the dependency sections
  and the base's own shape. A recorded reference tree can be stale-generation:
  a seam call that the base replaced with an embedded helper will not compile
  when the seam crate is a dev-dependency. The merged base wins for code it owns.
- A finding scoped by diff (review or conflict) that names files the PR no
  longer carries gets `not introduced by this PR` with the diff stat; those
  replies are formulaic and scriptable — generate them mechanically and stage
  the batch for the user's exact-text approval before posting anything.

## Host traps

- Per-PR `CARGO_TARGET_DIR` caches under `~/.cache/btcrs-wt/` fill /home and
  fail builds with ENOSPC misread as gate failures. Sweep completed lanes'
  `-target`/`-tmp` dirs (regenerable); keep in-flight ones. Re-run the failed
  gate after freeing space before judging any code.
- This harness exports a zsh `cd` wrapper that breaks scripts' internal `cd`
  and retargets git commands into the shared checkout. Run repo scripts with
  `bash -c 'unset -f cd; ...'` and prefer `git -C <path>`.
- F-string braces in eval dispatch bodies (`{name,other}`) raise NameError and
  silently skip pool creation; double them or drop them.

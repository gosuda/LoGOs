---
name: pr-conflict-campaign-orchestration
description: "Clearing merge conflicts across multiple open PRs concurrently (stacked chains, concurrent merges, workpool workers). Absorbs multi-PR conflict clearing campaigns, bottom-up wave dispatch, copied-parent anchoring, fork-PR pushes, worker salvage, and live merges."
---

# Multi-PR conflict-clearing campaign

Per-hunk resolution mechanics live in `resolve-merge-conflicts`, `stack-restack-conflict-families`, and `decomplexify-restack-drift-repairs`. This skill owns the campaign layer: a live PR graph, dependency-chained dispatch, and worker salvage.

## Survey and chain map

- One `gh pr list --state open --json number,headRefName,baseRefName,mergeable` query; build chains from head -> base pairs. `mergeable: UNKNOWN` persists on large stacked diffs; the rebase attempt is the ground truth, not the flag.
- A CONFLICTING flag can be a copied-parent artifact: the branch history carries copied sibling-lane commits, so GitHub's merge-base range sweeps 100+ foreign commits while the lane's own commits replay cleanly. Anchor at the lane's own root parent (the copied-parent boundary), not merge-base. Several PRs resolved with zero conflict stops after re-anchoring.
- The same head branch can back two PRs: one merged earlier on a queue line main never absorbed. The replay drops patch-identical commits as empty (take `@ours` when main holds the evolved form) and merges the rest genuinely.

## Dispatch geometry

- Workpool, one item per PR, waves. Dispatch a PR only after its base settles (base PR pushed or skipped). A drained pool is the phase barrier; create a new pool per wave. Loop until dry: dependents flip when a base force-pushes.
- Items self-skip (report NO-CONFLICT, touch nothing) when `gh` reports MERGEABLE. Never rewrite a clean branch; SHA churn serves nobody.
- Live-topology rules in every item: base branch deleted by an external merge tool -> rebase onto the retargeted base from `gh pr view --json baseRefName`; PR MERGED/CLOSED -> NO-OP with evidence; base-SHA stability re-check immediately before push (redo the rebase and re-gate if it moved); never merge, close, retarget, or comment — the user's tool owns those.
- Workers die on provider quota mid-rebase. Their worktrees hold resumable state. Salvage: read `history://<worker>` for its analysis, inspect `git status` in its worktree, `git rebase --continue` rather than abort. When agent wakes fail, the parent finishes the gate and push itself.

## Push discipline

- Fork PRs: the head lives on the contributor fork. Check `maintainerCanModify`; lease-push to the fork URL. If false, resolve locally and report BLOCKED-FORK. NEVER push a same-named origin branch: it does not update the PR.
- Lease against the live remote tip: `--force-with-lease=refs/heads/<branch>:<ls-remote sha>`, never bare `--force`.
- Gate before push: `./scripts/ci-pr.sh fmt`, `./scripts/ci-pr.sh clippy` (all feature profiles), `cargo nextest run` on the touched crates. Capture raw exit codes; a pipe masks them. Fixture-dependent process-harness tests need `scripts/provision-ci-reference-fixtures.sh core` inside the worktree (the path is `<worktree>/target`, not `CARGO_TARGET_DIR`).

## Traps

- The harness exports a zsh `cd` wrapper (`__zsh_like_cd`) that breaks a script's internal `cd`: a rebase can silently run in the main checkout. Use `git -C`, absolute paths, or `bash -c 'unset -f cd; ...'`. After any worker failure, check the main checkout for `rebase-merge` state; in one case an untracked-file collision aborted the stray rebase by luck.
- `rerere` silently replays resolutions and can clobber a file wholesale (one file went 0-diff vs HEAD against a 312-line patch). Audit every auto-resolved stop with three-way `:1:`/`:2:`/`:3:` reasoning.
- Agent wakes ride the `advisor` model role; when its providers are exhausted, wakes fail while the parent's own tools work. Prefer parent-side salvage over wake loops. For provider walls (402 insufficient credits, 429 quota), probe with `omp -p --no-session --no-tools --no-lsp --model=<m>` before reordering `modelRoles`, demote the condemned providers to trail, and tell the user about the `~/.omp/agent/config.yml` edit.
- Parent proof pass after every wave: re-survey all open PRs in one query. The end state is zero CONFLICTING. A PR that is MERGEABLE but behind its base is out of scope unless a later base move flips it.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `campaign-pr-conflict-clearing` | Use when every open PR on a GitHub repo (a stacked campaign included) must end conflict... | [campaign-pr-conflict-clearing.md](references/campaign-pr-conflict-clearing.md) |
| `pr-conflict-wave-orchestration` | Use when many open PRs on one repo report merge conflicts (or a stacked-PR graph must b... | [pr-conflict-wave-orchestration.md](references/pr-conflict-wave-orchestration.md) |
| `pr-conflict-wave-live-merges` | Use when resolving merge conflicts across many stacked PRs while a concurrent tool merg... | [pr-conflict-wave-live-merges.md](references/pr-conflict-wave-live-merges.md) |


---
name: resolve-pr-conflicts-under-concurrent-merges
description: "Use when resolving merge conflicts across many stacked PRs while another tool or person concurrently merges and deletes branches: chain-ordered wave dispatch, live-topology rules, quota-death worker salvage, and loop-until-dry convergence proof. Not for one in-progress rebase: use resolve-merge-conflicts."
---

Procedure for clearing merge conflicts across every open PR on a repo while a stack tool (or human) concurrently merges PRs, deletes merged branches, and retargets dependents. Extends resolve-merge-conflicts (per-hunk discipline) and stack-restack-conflict-families (resolution shapes) with the campaign mechanics those skills assume away.

## Scout (before any worker)

One `gh pr list --state open --limit 100 --json number,headRefName,baseRefName,mergeable` query: build the head->base graph, group into chains, and list the CONFLICTING set with each chain's root. GitHub's `mergeable` flaps and returns `UNKNOWN` for large stacked diffs — treat it as advisory only; the rebase attempt is the deterministic conflict test. Never loop `gh pr view` per PR for the survey.

## Wave protocol

1. Dispatch one item per PR, bottom-up per chain: a dependent starts only after its base's branch settles (its fix push, or proof its base never moved). A PR whose base is another PR's branch NEVER goes in the same wave as that base.
2. Each item self-skips: poll `gh pr view <N> --json mergeable` up to 5x60s; on MERGEABLE report NO-CONFLICT and touch nothing. This makes dependents cheap to dispatch speculatively.
3. Create one named workpool per wave; push later-discovered items into the still-active pool; after a drain, re-survey and dispatch the next wave (loop until dry). Verify convergence by re-survey yourself — worker claims are evidence, not truth.

## Live-topology rules (put verbatim in every item)

The concurrent merger rewrites the graph under you: (a) if the base branch disappears mid-flight, fetch and rebase onto the PR's retargeted base (`gh pr view <N> --json baseRefName`); (b) if the PR reports MERGED/CLOSED, stop and conclude NO-OP with evidence — never resurrect or create a deleted branch; (c) before pushing, re-verify the base's remote SHA equals the one the rebase used, else redo the rebase and re-gate; (d) never merge, close, retarget, or comment on any PR.

## Anchoring trap

Stacked lanes carry copied or synthetic parent generations; `git merge-base` then sweeps sibling lanes into the replay. Anchor at the lane's own root (the parent of the first lane-authored commit; verify the replay set equals `gh pr view <N> --json commits`). Duplicated content the base already absorbed resolves to `@ours` and drops empty. When the base's merged design differs from the lane's stale-generation rewrite of the same region, the BASE wins — discriminate by compiling constraints (e.g. a dependency listed only under `[dev-dependencies]` proves a production call shape impossible) before porting either side.

## Worker quota-death salvage

Provider walls kill subagents mid-task (402 insufficient credits / 429 rate limits). The work survives in the worktree: verify `git status`/`git log` of the stopped state, then resume via a new item (or `hub send` to the idle agent) that names (1) the exact stopped state (rebase stop number/commit, what is staged), (2) `history://<dead-agent>` as the prior analysis pointer, (3) resume-preferred wording (`git rebase --continue` beats abort+redo), and (4) an acceptance that allows PARTIAL reports naming the next stop. Each resume round advances; do not restart from scratch. Parent-finish anything mechanical that remains (gate + push).

## Gates before every push

`./scripts/ci-pr.sh fmt` RC 0, `./scripts/ci-pr.sh clippy` RC 0 (fix every lint), `cargo nextest run` scoped to the crates the replay touched; raw exit codes (never through a pipe). Provision the pinned Core fixture (`scripts/provision-ci-reference-fixtures.sh core`) per worktree or process-harness tests fail environmentally. Fold drift repairs into their owner commits (`--fixup` + autosquash); delete `*.orig`/`*.rej` before `rebase --continue`. Lease-push against the live remote tip: `--force-with-lease=refs/heads/<branch>:<ls-remote-sha>`.

## Shell traps

A zsh `cd` wrapper function breaks scripts' internal `cd` and sends operations into the shared checkout: run everything through `git -C <path>` / absolute paths / `bash -c 'unset -f cd; ...'`. Never let a worker `git add -A`.

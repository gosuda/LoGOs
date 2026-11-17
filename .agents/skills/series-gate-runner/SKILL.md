---
name: series-gate-runner
description: "Use when the task is one of the Worktree campaign orchestration procedures: Procedure coordinates parallel lanes or worktrees in one campaign: ownership, false-green guards, salvage, or resume. Read the matching references/<slug>.md for the situation detail."
---

# Series gate runner

Run gate rows against one tree per commit without a checkout per row.

## Setup
- Stage dir: a separate worktree dir (e.g. `/tmp/series-gates/stage-N`) with its own index file (`$stage.index`) via `GIT_INDEX_FILE` env. Never touch the real worktree.
- Rows file: `id<TAB>tree<TAB>cmd1;;cmd2;;…` in commit order. Runner does `git read-tree -m -u prev next` under the index, `diff-files --quiet`, then runs `cargo check --locked --workspace --all-targets --all-features` plus row commands, stops at first failure, writes `logs-N/<id>.log`.
- Build cache: shared `CARGO_TARGET_DIR` per campaign so only the changed crates recompile. `CARGO_BUILD_JOBS=4`.

## Resume discipline
- On fail: read the row log tail, classify (flake | missing-forward-commit | real defect), rebuild a resume rows file with `--skip` lines appended to the failing cargo command ONLY for tests proven to fail at that tree (verify by running the exact test in isolation at that tree), then resume from the PREVIOUS tree so the failed row re-runs.
- Never skip a test you haven't reproduced in isolation at that exact tree.
- A runner-killed row (exit 143 / outer timeout) is not a failure — resume from its tree.
- `read-tree` needs the TREE hash, not commit: `git rev-parse <commit>^{tree}`.
- `git log a..b` lists commits; a row's tree is the commit's tree (use `^{tree}`).

## Known classes in dalgona
- Stray-prober failures: a localhost `Go-http-client/1.1` prober hits ephemeral `start_http_fixture` ports with bodyless `GET /` and panics the raw-socket fixture. Fix is on the tip branch; apply it to the stage tree (test-infra only) rather than skipping a quarter of the MCP suite. Symptom: `Invalid JSON value at line 1 column 1` in `http_reply`, intermittent under load.
- Missing-forward-commit: cancellation tests failing in pre-`4d7aa5af` trees because the fixture lacks the `answer_pending` pump — compensate with `--skip`.
- Flakes: rerun the single test in isolation; 3/3 isolated pass = flake.
- Push targets: fix branches → `upstream` (GitHub), feature mirror → `origin` (GitLab).

## Absorbed situations

- skill://series-gate-runner/references/campaign-lane-mechanics.md (references/campaign-lane-mechanics.md): Run multi-lane code campaigns: weave-marker conflict surgery, budget-stalled agent resume, scout tool limits, capacity-gate bisection."
---

# Campaign lane mec
- skill://series-gate-runner/references/campaign-wave-failure-triage.md (references/campaign-wave-failure-triage.md): Use when a multi-worktree campaign wave (stacked-PR conflict clearing, review-fix waves) loses workers mid-task to provider quota/rate walls, gates fail with di
- skill://series-gate-runner/references/chunked-review-fix-worker-discipline.md (references/chunked-review-fix-worker-discipline.md): Use when one PR's many review findings are chunked across several fixer workers, especially in a shared worktree or under a flaky model provider: file-ownership
- skill://series-gate-runner/references/comment-purge-campaign-orchestration.md (references/comment-purge-campaign-orchestration.md): Use when orchestrating a repo-wide comment or docs purge across many parallel workers: proves comment-only edits with diff.external-aware commands, keeps HEAD r
- skill://series-gate-runner/references/comment-purge-proof-under-external-diff.md (references/comment-purge-proof-under-external-diff.md): Use when parallel workers strip comments from a Rust workspace and claim \"comment-only\" proofs with git diff, especially when a repo sets diff.external (difft
- skill://series-gate-runner/references/delegated-worktree-campaign-traps/SKILL.md (references/delegated-worktree-campaign-traps/SKILL.md): Operational traps when orchestrating multi-worktree campaigns: session-root paths, shared target dirs, cd hook races, synthetic scaffolding, interceptor artifac
- skill://series-gate-runner/references/land-multi-lane-wave.md (references/land-multi-lane-wave.md): Use when landing a multi-worker campaign wave: triage cross-lane reports, run the parent proof gates, and cut per-target commits through a gate-bearing pre-comm
- skill://series-gate-runner/references/lane-wave-coordination.md (references/lane-wave-coordination.md): Use when orchestrating parallel worker lanes over one shared tree (multi-worker coding waves, campaign integration): file-disjoint cuts, single-writer merge own
- skill://series-gate-runner/references/merge-parallel-agent-branches.md (references/merge-parallel-agent-branches.md): Use when merging or cherry-picking parallel worktree or background agent branches whose agents amend their commit after first sighting: wait for the final hash,
- skill://series-gate-runner/references/multi-worktree-campaign-traps.md (references/multi-worktree-campaign-traps.md): Use when running a multi-worktree stacked-PR campaign (codemods, rebases, fixup folds, gates, force-pushes): the harness traps that silently rewrite the wrong c
- skill://series-gate-runner/references/omp-eval-agent-dag-scheduler.md (references/omp-eval-agent-dag-scheduler.md): Use when running a long multi-agent DAG campaign from the omp eval kernel (agent() handles, tick loop, worktrees per node): approved-plan injection bloat, subag
- skill://series-gate-runner/references/preserve-checkout-under-shared-eval-workers.md (references/preserve-checkout-under-shared-eval-workers.md): Use when parallel worktree workers share a persistent evaluator, pool items omit full write paths, or files change after handoff; freeze writers and restore onl
- skill://series-gate-runner/references/probe-branch-exports-without-module-duplication.md (references/probe-branch-exports-without-module-duplication.md): Use when a branch-only export probe mixes bare-specifier and relative-source imports through symlinked node_modules. Prove module identity before trusting the r
- skill://series-gate-runner/references/reed-worktree-lifecycle.md (references/reed-worktree-lifecycle.md): Use when managing reed''s .outline/worktree/* checkouts: identify stale merged branches vs live work, harvest a dead worker''s staged diff, and clean up worktre
- skill://series-gate-runner/references/run-unlazy-orchestrated-gates.md (references/run-unlazy-orchestrated-gates.md): Use when running the unlazy skill in orchestrated mode (tree 4+), authoring .outline/GATES.md or leaf gate ledgers programmatically, or reporting gate status. M
- skill://series-gate-runner/references/shared-tree-multi-lane-campaign.md (references/shared-tree-multi-lane-campaign.md): Coordinate parallel subagent lanes editing one shared checkout: transient-break cadence, probe-surface rules, single-writer merge ownership, and lane-addressing
- skill://series-gate-runner/references/stack-campaign-fetch-and-target-hygiene.md (references/stack-campaign-fetch-and-target-hygiene.md): Use during multi-worktree stacked-PR campaigns when running git fetch --prune, restoring local safety tags, or when parallel cargo builds hit disk quota or inod
- skill://series-gate-runner/references/subagent-salvage-and-continue.md (references/subagent-salvage-and-continue.md): Use when a background task worker failed and its worktree under .outline/worktree/<lane> may hold landed commits or uncommitted salvage, so only the remaining s
- skill://series-gate-runner/references/worktree-codemod-and-restack-traps.md (references/worktree-codemod-and-restack-traps.md): Use when running a codemod (ast_edit) or restacking stacked-lane branches across git worktrees in a multi-PR campaign: covers the ast_edit session-root path tra
- skill://series-gate-runner/references/worktree-lane-gate-traps.md (references/worktree-lane-gate-traps.md): Use before trusting any delegated worktree lane's gate, red/green proof, or restack in a multi-worktree campaign: the seven harness traps (shared CARGO_TARGET_D

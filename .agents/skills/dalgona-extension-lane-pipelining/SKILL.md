---
name: dalgona-extension-lane-pipelining
description: "Author later-phase extension workstreams in parallel with a running repository-restructure campaign: dependency-ready lanes in their own worktrees at the campaign tip with pinned briefs, then stacked landing with path-diff gates, merge rules, and seeded-worktree consumers."
---

# Pipelining extension lanes alongside a running split campaign

Use when a big repository-restructuring campaign (package moves into new trees) runs in one worktree while later-phase extension workstreams could start early.

## When a lane may start early

The extension contract's own order rule endorses it: "Execute the dependency-ready portions in the schedule below, interleaving phases where their shared declarations require it." A lane may author in parallel when either:

- It is a pure NEW package at its final path with no imports on code the campaign still moves (e.g. a value-contract package importing only stdlib + the json token API), or
- Every file it touches is already at its final path because the campaign's relevant move group already landed (verify with `ls` in the lane worktree, not memory).

## Rules

- One worktree per lane: `git worktree add --detach .outline/worktree/<lane> <current-campaign-tip>`. Pin the tip sha in the brief; verify with `git log --oneline -1` in the lane worktree before dispatch. Do NOT pull or rebase the lane while the campaign runs.
- Briefs must carry: exact base commit, exact worktree path, scope limited to named files, the landing rule (stacked after the campaign completes; never committed inside the campaign worktree; never pushed), the authoritative contract file path to read first, and the explicit skip-gates/no-commit instruction (package-local test + vet only).
- Never touch files in the campaign's remaining move groups; check the campaign's group table for overlap before authoring (docs moves in the campaign's step 4 collide with lane briefs that mention docs — route doc edits to landing time, not the lane).
- Route tiny fixes inside the campaign worktree (e.g. a missed masking site) to the campaign agent as an inserted micro-task between its commits; running a second hook in the same worktree races the campaign's own verify.
- Batch lane dispatches: spawn every dependency-ready lane in ONE task message, each brief self-contained per the above; never serialize independent lanes.
- Before dispatching a later-phase lane from a scout brief, check the brief's dependency map first — many later-phase steps target artifacts of earlier unlanded phases and are NOT dependency-ready despite the brief existing.
- Chaining steps that consume a lane's own step-1 declarations: send the step-2 assignment to the SAME idle agent in ITS worktree (declaration stays in-tree); never base a new lane on another lane's uncommitted files unless you seed the new worktree with a copy and pin a re-sync checkpoint.

## Landing (after the campaign's final head F exists)

Keep a durable landing ledger (in the repo, e.g. `.outline/landing-order.txt` — never /tmp): ordered lane list, serialization edges, merge rules, spec debt. Then per lane, in ledger order:

1. PATH-DIFF GATE before any copy: `comm` the campaign-changed paths (lane-base..F) against the lane's modified tracked paths. Paths only the lane changed → copy per-path. Paths the campaign ALSO changed → section-level merge onto F's version, never whole-file copy. Untracked new dirs (pure adds) are always safe.
2. Whole-file-copy prohibitions for files the campaign rewrote (path rewrites in DESIGN.md, THIRD_PARTY_NOTICES.md, docs): apply only the lane's new sections onto the campaign's file.
3. Renames: a lane's `git mv old new` needs take(new) PLUS explicit `git rm old` at landing — copy-only leaves duplicate symbols.
4. Semantic reverts: a lane based before a mid-stack fix commit (e.g. a masking fix) silently reverts it when its file lands whole; re-apply the fix's hunks and gate on the fix's own test as oracle.
5. Same-commit spec debt: per repo contract, each landing commit carries its spec topic updates (write them at landing against the landed tree) and any boundary decision rows.
6. Commit each lane through the exact-tree gates (eval commit namespace, take-per-path, repo hook as receipt) onto the cumulative head; re-run the hook per commit.

## Seeded-worktree lanes (consuming another lane's uncommitted package)

- Seed by copying the producing lane's uncommitted dir into the new worktree; the consumer imports it read-only (never modify, never in its report scope).
- Re-sync the seed whenever the producer settles (verify producer green FIRST on the exact tree, then `rsync -a --delete` + `diff -rq` until identical). A producer may touch files after its "done" notice — trust mtimes and diffs, not notices; re-verify green on the post-touch-up tree before syncing.
- Landing order: producer commits first; the consumer's commit takes ONLY its own new files (the seed dir is already present from the producer's commit).

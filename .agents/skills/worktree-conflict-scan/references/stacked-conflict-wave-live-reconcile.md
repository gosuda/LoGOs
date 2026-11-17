---
name: stacked-conflict-wave-live-reconcile
description: "Use when clearing merge conflicts across stacked PRs while a concurrent writer pushes to the same branches: the two push classes with their guards, the classify-keep-never-clobber reconcile, content-marker verification over SHA ancestry after whole-stack rebuilds, copied-parent boundary anchoring, owner-outside-range base-repair routing with the ask-gate stop, and the query-then-dispatch survey loop. Not for resolving one in-progress rebase: use resolve-merge-conflicts."
---

# Stacked conflict wave with live concurrent writes

Fleet-wide conflict clearing on stacked PR branches while another actor pushes
review work to the same branches. Every rule below was forced by a real incident.

## Survey loop (dispatch discipline)

- Conflict state comes only from a fresh query (`gh pr view N --json mergeable,mergeStateStatus,headRefOid`).
  Never infer from list absence; never call UNKNOWN a conflict. UNKNOWN right after a push is recompute lag.
- Dispatch a restack only on a query-proven CONFLICTING with a head stable across two queries.
  Heads that move every query mean a concurrent writer is mid-sequence: racing them costs a reconcile.
- Query-then-dispatch one cascade position at a time, bottom-up: each base move re-conflicts its dependents.
- Claim zero conflicts only from a full fresh survey after the last push. Totals older than one push are last-known.

## Two push classes and their guards

- ADDITIVE (new commits on top of the remote tip): the remote tip MUST be an ancestor of HEAD before push.
  This is the stale-base-clobber protection.
- REWRITTEN (restack or force): the old head is intentionally superseded and MUST NOT be an ancestor.
  Protections: (1) lease against the exact fetched SHA (`--force-with-lease=refs/heads/BRANCH:LIVE-SHA`);
  (2) on lease reject, STOP and reconcile both lineages. Never clobber.
- Rebase onto the base's CURRENT tip. If the named base SHA is stale and the live tip is a
  byte-identical tree, re-anchor onto the live tip and record the deviation.

## Reconcile after a lease reject (concurrent writer landed work)

1. Fetch the concurrent tip. The concurrent delta is each concurrent commit's OWN diff
   (commits straddle intermediate tips; a single range diff misses some).
2. Classify every hunk against your local tree semantically (the fix's meaning present, with file:line
   quoted). Text-presence counts and contiguous-block matches prove only verbatim absence:
   they cannot distinguish a genuine change from an equivalent rewording. Label them genuine-or-diverged
   and leave keep/drop to exact hunk review. A hunk whose fix the tree already carries in cleaner form
   is already-present; keep the cleaner local form and record the drop.
3. Apply the genuine parts: cherry-pick in chain order preferred; partial commits apply only their
   genuine hunks. Fallback: one net commit titled "Fold the concurrent review feedback" whose body
   names the source SHAs and the classification.
4. Re-gate the reconciled tree (full gate set, below) and verify BOTH sides' markers present.
   Push with a fresh lease (re-ls-remote immediately before; recurse if the tip moved again).

## Content markers over SHA ancestry

After a whole-stack rebuild or a divergent history rewrite, SHA ancestry lies: the fix you verified
can appear "lost" while its content sits under a new SHA (same subject or rebuilt commit).
Verify by tree content markers (symbol counts in the exact file, behavior present), and require the
real build proof separately: gates on the exact final tree. Symbol counts and commit subjects prove
content presence only; they never prove build or gate status.

## Boundary anchoring for copied-parent lanes

Stacked branches carry copied generations of their parents' commits. The lane's own commits are the
ones above the topmost copied commit, not above the merge-base. Anchor the replay there. If stale
copies sweep into conflict resolution, abort and re-anchor; copies already upstream auto-drop.
Compare trees after any abort (byte-identical = zero content lost).

## Owner-outside-range drift

Drift whose owner is not in the lane range (base code, parent modules) NEVER gets patched in the
lane PR. Fix it on the BASE branch that owns it (find the owner with `git log -S` and the PR
correlation), or report it. A repair that changes a public API surface (visibility narrowing,
method removal) triggers the ask-gate: report the finding, the owner, the caller inventory, and a
proposed diff as unapplied text. Nothing applies without the human's word.

## Gate set on the exact final tree

fmt RC 0; `./scripts/ci-pr.sh clippy` RC 0 ALL profiles (bare cargo clippy misses per-crate profiles);
scoped nextest on touched crates. Environment first: mkdir the worktree TMPDIR root; provision
reference fixtures via scripts/provision-ci-reference-fixtures.sh core when absent (fixture misses
present as many test failures that are not code failures). Prove pre-existing base-red by
byte-identity of the gate's input crates between base and head.

## Harness and fleet traps

- One worktree per worker. Shared worktrees lose siblings' work on any restore.
- Serialize gates; concurrent gate runs starve each other and inflate wall.
- Read-only subagents cannot run `git show`: do commit-scoped work in the parent or a bash-capable lane.
- Reports must distinguish measured from inferred: recompute state only from a query; CI state only
  from inspecting checks (mergeStateStatus says mergeability, not check progress).

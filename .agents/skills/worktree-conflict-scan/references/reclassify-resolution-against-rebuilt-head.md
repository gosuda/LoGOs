---
name: reclassify-resolution-against-rebuilt-head
description: "Use when a concurrent writer rebuilds a PR branch under a completed local conflict-resolution (new head merges newer main or a new model), so the local resolution is dead as a push candidate and its fixes must be re-audited as reference intent against the live head. Covers the derived-manifest discipline, the object-anchored side-identity exclusion test, novel-content rows, the audit-class vs thread-class taxonomy split, and the head-stability guard. Not for proving a rebuild content-preserving: use reconcile-rebuilt-lanes-with-equivalence-gate."
---

When a writer rebuilds a branch mid-campaign (e.g. 33fc -> fcb -> 7505 -> 2528), a completed local conflict-resolution can be invalidated wholesale: its target model may no longer exist. Never push it as-is (it regresses the branch). Reclassify instead.

## Procedure

1. Classify the head move first, read-only: ancestry (`merge-base --is-ancestor <old-head> <new-head>`) + changed-path enumeration. DESCENDANT + overlapping paths = reclassify; DIVERGENT = report the rewrite delta first, do not auto-rebuild.
2. Kill the local resolution as a PUSH CANDIDATE. Keep it as (a) historical evidence (old-base red/green/mutations, drops-with-proof) and (b) the REFERENCE INTENT for fixes the new head may have lost.
3. Audit every audited behavior against the live head's own contract, pinned to the exact OID:
   - (a) asserted in the new model's terms -> no work; cite its test anchors.
   - (b) implemented differently but equivalently -> keep the writer's; cite the anchor.
   - (c) silent -> decide from documented contract (comments/PR descriptions), state the basis.
   Transplant INTENT only where the new contract still demands the behavior, adapted to the new surface (never revert the writer's signatures without a stated reason).

## Item manifest: derive, never carry

Never cite an item count from memory ("the 40"). Derive the manifest from the work:
- item set = every resolution hunk in the local resolved tree (diff against the resolution base; name the exact ref used), cross-referenced with the worker hunk reports as the conflict-site index;
- decision granularity = conflict-block sites; raw diff hunks are only the containing inventory;
- re-derive totals with `fend`, and reconcile intermediate sums explicitly (a mid-report drift is a record defect).

## Side-identity exclusion test (non-report hunks)

Do not blanket-exclude non-report hunks as "merged content": the local fixes and pin tests added during resolution are exactly the non-report decision-bearing hunks the new head may lack.
- Exclude a hunk only if its content is byte-identical to the corresponding region in a merge side tree (proof named: side + file + line byte-range equality, object-anchored via blob SHAs).
- NOVEL only when neither parent tree contains the bytes -> it becomes its own item row.
- Assumed side naming is not evidence: prove side identity from git objects (`git cat-file` blob equality against `parent:path`).

## Record discipline

- Two class taxonomies collide easily: label columns `audit-class` ((a) satisfied / (b) equivalent / (c) missing; PARENT = inherited judgment kept with its provenance anchor) vs `thread-class` (a = finding / b = obsolete-or-not-introduced). Never coerce an inherited judgment into a fresh worker's class.
- Count-drift traps: joining overlapping paged artifact reads double-counts hunks (a phantom `@@`); settle any count mismatch with a byte-identical regen + a single-program count BEFORE any completeness claim.
- Head-stability guard: before landing the disposition table and again before confirming any follow-up, re-check the live head OID still equals the pinned one. A moved head means reclassify again, not reconcile.
- Hung audit jobs (an absence check looping past ~1h with zero new evidence) are a hung-job class: cancel, fold the remaining step into the job holding the tooling, and point the row's evidence at the substitute check, never the dead job.

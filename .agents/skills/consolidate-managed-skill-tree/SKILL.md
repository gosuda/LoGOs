---
name: consolidate-managed-skill-tree
description: "Use when reducing a large managed or authored skill tree into fewer job playbooks with a judged mapping, a disposition ledger, and pointer rewrites before any deletion; not for folding one already-approved family."
---

Merging hundreds of skills needs a measured map and a ledger, not prefix grouping. Prefixes, shared first tokens, and similar descriptions surface candidates; none proves two skills share one procedure.

## Measure the baseline first

1. Enumerate the real tree: one directory per skill, counting only children that contain `SKILL.md`. A `plugins/` layout does not exist in a flat managed tree; counting with the wrong enumerator returns zero and voids every later percent.
2. Read the attribution file, or record that none exists. A missing `NOTICE` or `LICENSE` is a finding, not a silent skip.
3. Record the count with its date. Every later percent divides by it.

## Classify with a frozen rubric

Write the job taxonomy as constants before loading any data. One `judge_batch` call hands the whole corpus to the host; never loop one judge call per skill and never fan skills to subagents to "review".

- State per unit: slug plus description first; add the procedure head when the description alone is ambiguous.
- Precedence inside the criterion: repository playbook when the procedure depends on that repository's facts, otherwise the cross-cutting procedure job; fact-only cards attach to the job that uses them.
- Include `new_job` as a label. A judge forced to choose among bad options invents a fit.

Then escalate. A verdict under about 0.6, or a `new_job` best fit, goes back through a second batch with the full procedure. Report three sets separately: high confidence, low confidence, unresolved. Never call the assigned total confirmed.

## Read the flagged bodies, never all of them

The judge classifies; the parent reads only what it flags. For the flagged set, dispatch disjoint read-only batches that return one line per skill: disposition, owner job, preserved sections quoted from the body, and the rejection reason when a job does not fit.

Two traps that invalidate a whole batch:

- Every subagent brief must carry the full job list. A scout without the catalog returns `defer-new-job` for skills that already have owners; those verdicts are evidence of a missing brief, not of a new job.
- A scout's "not owned by X" line is reasoning, not proof. Keep both readings in the ledger rather than overriding a body-backed rejection.

## Assign a survivor before retiring anything

Job labels are buckets, not directories. Each job needs one surviving `SKILL.md`, and that file's description must carry every absorbed trigger, because the loader matches on description only. Name the survivor per job and mark which survivors must be authored.

An unread skill is never hand-merged. Copy its `SKILL.md` to the owner job as `references/<slug>.md` unchanged; that preserves every step without an analysis pass.

## Census inbound pointers across the whole corpus

Before deleting any directory, grep every slug planned for retirement across every remaining description and body. Route hints such as "Not for X: use Y" and body cross-references keep a retired name alive, and a dead slug routes silently to nothing. Record the map in the ledger: slug, referring descriptions, referring bodies.

## Write the ledger outside the skill tree

Put the ledger in the harness documents directory, never inside the tree the harness enumerates. State projected numbers and actual numbers as separate rows; while nothing has been executed, actual removed is zero.

Include: baseline count and date, survivor per job, deferred candidates, retired count, net reduction, percent, untracked directories held, execution preconditions, and the inbound pointer map.

## Protect what version control cannot restore

Run `git status` in the skill repository before any removal. An untracked skill is unrecoverable by checkout; copy it out first. A skill that appeared after the baseline is ambient work, not a ledger member: exclude it or ask its owner, never fold it on resemblance.

## Gate the destructive pass

Removing a skill directory is an observable surface that other skills cite. Classify each retirement by spine precedence: fold into the owning job, merge two skills sharing one procedure, generalize a confirmed special case, purge an exact duplicate, delete only when empty or obsolete. A rough percentage target never authorizes a forced fold.

Execute only after an explicit authorization that names the ledger. Until then, report the map, the ledger path, and the blocked preconditions.

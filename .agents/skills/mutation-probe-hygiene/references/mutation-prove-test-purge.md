---
name: mutation-prove-test-purge
description: "Apply tests-purge-unneeded in a large repo: classify via scouts, then prove-and-delete candidates per mechanism (tautology, umbrella-duplicate, row-duplicate, fixture-echo) with agents sharing one checkout; do not commit inside agents."
---

# Mutation-prove test purge (large-suite application of tests-purge-unneeded)

## When
A repo-wide test purge is requested and the audit finds tens of candidates across
Rust + Bun/TS suites. Single-tree, multi-agent proof campaign — worked end-to-end
on gosuda/pi-oxidized (72 deletions, 6 load-bearing keeps, zero false deletes).

## Phase 1 — classify (read-only scouts, parallel)
Dispatch one scout per disjoint surface (scripts/*.test.ts, crates/*/tests,
packages/*/tests, inline #[test] files by count). Require per test:
file, real test name, verdict {candidate|keep|unclear}, reason, and for
candidates the one-sentence failure mode it would need to catch.
Boundary keeps: wire/protocol parity, error semantics, security invariants,
real-I/O, literal-count drift witnesses.

## Phase 2 — proof kind per mechanism
- TAUTOLOGY (asserts only its own literal / never imports the production
  constant): static "unobservable" proof; optionally garble the module constant
  and confirm the test still passes.
- DUPLICATE-OF-UMBRELLA (per-witness `expect(verifyX()).toEqual([])` where the
  umbrella test asserts `runWitnesses() === []` over identical inputs): inject a
  dummy violation into the shared verifier; BOTH must fail → candidate redundant.
- DUPLICATE-OF-ROW (per-row test subsumed by an exhaustive loop over the same
  table): mutate the production lookup for that row; the loop test must fail.
- FIXTURE-ECHO: mutate the production pipeline to drop the fixture's return;
  still-pass = vacuous. If production lives in a protected/uncommitted lane,
  use a static proof (assertion already true before the action under test, or
  pipeline ignores that field) — reading lane files is fine, editing is not.
- COMPILE-TIME-ONLY / DEAD FN / SELF-AUDIT (no runtime subject): delete outright.
- Load-bearing catch: if the injected mutation fails ONLY the candidate (no
  other test), revert and KEEP with the recorded catch. Typical catches found:
  sole constant pins, distinct switch arms, misnamed-but-real callers.

## Shared-tree discipline
- Agents MUST NOT commit. Deletions stay in the working tree; commit in batches
  per suite at the end (one commit per surface with the mechanism named in the
  body).
- Mutation safety: `cp` a byte-exact backup before editing production; restore
  after the probe; `git status --porcelain` must show the file clean.
- Serialize cargo work in ONE agent (shared target dir + cross-crate builds);
  bun-test agents may run in parallel over disjoint file sets.
- User-lane files (uncommitted WIP): enumerate explicitly in every agent brief;
  forbid edits, allow reads.

## Cleanup rules observed
- Deleting a test's sole consumer of a production constant → remove the constant
  in the same commit (cutover).
- When a purged test carried a small piece of unique coverage, strengthen the
  surviving src unit test first (exact goldens, boundary pins), then delete.
- Retarget doc/verdict pointers that named the deleted test file.
- Whole-file delete leaves dead `use` imports — prune them in the same edit.

## Output contract
Per candidate: {file, test, verdict deleted|kept, proof kind, mutation +
observed result}. Report ends with deleted list, kept-with-reason list, suite
status, and `git status` cleanliness proof for every probed production file.

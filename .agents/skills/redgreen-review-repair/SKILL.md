---
name: redgreen-review-repair
description: "Run a bounded local review-and-repair batch with exact snapshots, disjoint parallel workers, independent oracles, and fail-before/pass-after evidence."
---

# Red-green review repair

Use for a supplied local finding batch that is authorized for reversible repairs. Keep the original scope. Do not commit, branch, push, or publish unless explicitly authorized.

## Bind the candidate

1. Record the repository, base revision, finding IDs, exact writable paths, and excluded operations.
2. Read the governing contract and current callers before judging a finding.
3. Snapshot every writable file, including untracked files, under a durable workspace path. Store SHA-256 digests. Never restore a dirty file with `git checkout`.
4. Compare the final tree against every scoped file hash, not only tracked files or the repair manifest.

## Parallelize only disjoint work

- Group findings by owning file and shared contract.
- Use one named workpool per independent wave, with at most four writers.
- Give each writer exact paths, requirements, and acceptance criteria. No writer runs shared gates or edits another writer's files.
- Wait for every writer to stop before building or testing the integrated candidate.

## Prove each repair

- Use the smallest root-cause repair at the owning boundary.
- Derive expected behavior from the contract or an independent oracle, not from the implementation.
- For test gaps, retain an executable oracle that observes the required boundary, not only final content.
- Run focused checks, full touched-crate suites, strict lints, formatting, and repository-required proof stages.
- Establish fail-before and pass-after with the same test. Snapshot the repaired bytes before any temporary mutation and restore them exactly afterward.
- For independent baseline cases, use separate test functions. A loop that returns on its first failure cannot prove later cases.
- Remove temporary instrumentation and verify no mutation flags or test hooks remain.

## Close honestly

- Request independent re-review of the final candidate and address concrete findings before closure.
- Record exact commands, observed counts, remaining blockers, and uncommitted placement in the existing audit ledger.
- Do not call the result clean while an accepted finding lacks retained proof.
- Do not claim full formal verification when a required pinned tool or model run is unavailable.

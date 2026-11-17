---
name: patch-wave-integration
description: "Fan out repair agents over a frozen source baseline, integrate their private patches into stacked integration copies, and verify each wave with gates before committing per-concern"
---

# Patch-wave integration

Use when many independent repairs must land on one shared source tree and the
tree must stay verifiable between waves.

## Layout

- Live tree stays frozen at the wave start; agents never edit it.
- Agents edit private copies (`<scratch>/<repair-name>/` with `.baseline` and
  edited files) and emit one unified patch each (`a/<path>` / `b/<path>`).
- The integrator keeps stacked copies: `integration-waveN` holds every accepted
  patch applied in order, plus the integrator's own corrections, plus its own
  `target/`. Each wave copies the previous wave's `src` and `target` (`cp -a`)
  so incremental builds stay cheap.
- Binaries per wave: copy `target/debug/*` into `bin-<letter>/` before applying
  the next patches, so gates can be rerun against any wave.
- Record baseline hashes (sha256 prefixes) of files agents will patch and cite
  them in every brief; agents must verify them.

## Dispatch rules

- One brief per concern; state the exact defect with observed evidence, the
  owning files, forbidden shortcuts (no Any-masking, no suppression, no
  relation weakening), the test expectation with its native oracle, and the
  patch output path. Forbid builds, tests, linters, formatters, and Git.
- Cap compiler-facet writers per the plan's parallel-writer limit; runtime gets
  its own single writer in its own worktree.
- Attribute false positives before fixing: diff screens pairwise (baseline vs
  each intermediate binary) so each defect is charged to the patch that caused
  it. Compare against native baselines; note that baseline line numbers
  exclude leading `// @directive` lines.
- If an agent's conclusion contradicts observation, re-probe with the smallest
  repro before believing it; several root-cause reports were wrong.

## Integration and verification per wave

1. `patch -p1 --dry-run` every incoming patch; resolve conflicts with a
   three-way merge (`git merge-file` base = the wave baseline copy).
2. Fix agent code that never compiled (imports, test-only breakage) in the new
   wave copy, not the frozen one.
3. Build, run the owning crate's unit tests against the pre-wave failure list,
   run the acceptance gates, rerun the case guard, and rerun the false-positive
   screen in the same mode the product uses (project-mode configs, not raw CLI
   flags, when CLI flag plumbing is itself suspect).
4. Clippy (`--all-targets -D warnings`) on the touched crates; a clippy
   baseline on the pre-wave tree separates inherited failures from new ones.

## Landing

- A read-only mapper splits the wave delta into ordered one-mechanism commit
  buckets (every hunk exactly once, dependencies stated, tests travel with
  their mechanism). The integrator assigns its own corrections into the owning
  bucket.
- Format once over the union of changed files at the end; never let agents run
  formatters.

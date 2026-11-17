---
name: campaign-wave-failure-triage
description: "Use when a multi-worktree campaign wave (stacked-PR conflict clearing, review-fix waves) loses workers mid-task to provider quota/rate walls, gates fail with disk or environment errors, or a worker's repair diagnosis looks wrong before you apply it. Covers parent-side salvage rounds, the dependency-section proof that inverts drift-repair diagnoses, ENOSPC-as-gate-failure triage, and the ask-timeout non-consent rule."
---

Costly failure classes in multi-worktree waves, and the recovery that worked. Complements pr-conflict-campaign-orchestration (the workflow), stack-restack-conflict-families (the resolutions), and parallel-multi-pr-review-resolution (the review discipline) — this skill owns only their failure triage.

## 1. Worker deaths on the model wall

Symptom: pool items return `failed` after 30-120 minutes with `402 insufficient credits` or `429 quota exhausted` from fallback providers, mid-task. The `task` model role's chain falls through its healthy primary to dead providers and the job dies instead of continuing.

- Diagnose from the transcript tail (`history://<worker>`): a death during premise verification means zero edits lost; a death mid-rebase/mid-fix means salvageable on-disk state.
- Salvage rounds: re-dispatch ONE resume item per dead worker, briefed with (a) the prior transcript pointer, (b) the exact on-disk state (worktree path, HEAD SHA, rebase stop point), (c) partial-report acceptance ("either completion, or name the exact stop and the plan for the next one"). Each round advances 5-10 stops on long rebases.
- Wakes (`hub send` to an idle agent) ride a different model role than workers; when wakes fail but workers run, the wake role is the dead one. Finish mechanical tails (gate + push) parent-side instead of waiting for a wake.
- Never push to a deleted base's branch or resurrect a merged PR's branch: a NO-OP with evidence is the correct outcome when the user's merge tool consumes PRs mid-wave.

## 2. Invert-check before applying a drift repair

A worker's drift diagnosis ("the replay lost X; port X from the old reference tree") can be WRONG when the reference tree predates a redesign that landed on the base. Before porting an old tree's shape:

- Check the dependency section, not just the line: `grep -n '^\[\|^<dep>' <crate>/Cargo.toml`. A dev-dependency means production code cannot call that crate, so any "port the seam call" repair is uncompilable by construction and the base's embedded form wins.
- Read the owning commit's message: "the spine walker is embedded here; the consensus primitive stays a dev-dependency" is a design decision, not drift.
- The repair target is the BASE's authoritative shape; the old reference is archaeology. Verify by `git diff <base> <lane-final> -- <file>` and classify each hunk as lane intent vs stale-generation residue.

## 3. ENOSPC masquerades as gate failures

`clippy RC=1` / `test RC=101` with `No space left on device (os error 28)` or "couldn't create a temp dir" are disk exhaustion, never lints. Per-worktree `CARGO_TARGET_DIR` caches under `~/.cache/btcrs-wt/*` accumulate across a campaign and can fill the home volume.

- Triage: `df -h` first, read the failure's actual tail before touching code.
- Recovery: sweep the regenerable caches of COMPLETED work items (`rm -rf` is safe for build caches with a known rebuild); keep only in-flight items' dirs. A full campaign sweep can return hundreds of GB.
- After freeing space, re-run the failed gates verbatim; do not "fix" anything the disk failure appeared to condemn.

## 4. Ask-timeout is not consent

When a consent gate (exact reply text, destructive action) is presented via an ask tool and it times out with an auto-selected option, that selection is NOT approval — even when the auto-selected option is the recommended "approve". Keep the texts staged in a durable file, post nothing, and wait for the user's explicit word. State the non-approval plainly in the status so the pending gate stays visible.

## 5. Mechanical beats model for uniform work

When a wave's output is formulaic (identical "not introduced by this PR" replies differing only in a quoted first sentence), generate it with a script over the findings digest — deterministic, instant, wall-proof. Reserve model workers for premise verification and real dispositions.

---
name: terminate-nonconvergent-review-loops
description: 'Use when codex, greptile, or roboomp keeps surfacing new defects in the code each fix just added across many rounds. Recognize the non-convergent loop, name the irreducible tension, and stop it. Not for one round of ordinary review feedback.'
---

# Terminate a non-convergent review loop

Automated reviewers (codex, greptile, roboomp) re-review after every push. On systemically complex code such as teardown paths, lifecycle state machines, and cross-module invariants, the code each fix just added becomes the next round's finding. The loop can run indefinitely while every finding stays real, so it feels productive: recognize it and stop.

## Signals: any two mean non-convergent

- The work has been declared `terminal`, `class closed`, or `proven` at least twice and a new round still found a real defect.
- Each round's findings live in the previous round's fix code rather than the original diff.
- Comprehensive audits keep missing paths the next round catches, which means the audit and test model is what is wrong.
- A new hang or data loss appears that the fix introduced.
- Advisories oscillate between `fix the real bug` and `stop the loop`. The oscillation itself is the tell of an irreducible tension, not a patchable bug.

## Procedure

1. Name the irreducible tension. Often two guarantees cannot both hold, for example a hard-bounded `/exit` against guaranteed no-loss for a callback that can ignore abort. That pair is impossible without a cancellable callback or a durable journal. Once named, it is a design or product decision rather than a bug: escalate instead of patching.
2. Separate regression from pre-existing. Fix only defects the branch introduced, and prove the split with a baseline runtime probe: check out upstream/main and reproduce the exact scenario. Pre-existing base limitations get documented, not fixed, because fixing them is scope creep and expands the loop.
3. Bind a hard stop before the next attempt. Pre-commit in writing: `ANY new defect after this attempt, minor, major, regression, or pre-existing-adjacent, means STOP and escalate. No reclassification.` Hold the stop even when the next finding looks bounded.
4. Escalate the disposition rather than self-deciding by continuing. Put the options to the user: close the PR, rebuild separately from base, or simplify to the sound core. A rebuild goes around an explicit lifecycle state machine with end-to-end validation, and a correct-by-construction rewrite beats N patches.
5. Never treat an `ask` auto-timeout as consent, especially for the exact decision escalated for a user call. Reversibility plus expert endorsement makes continuing defensible, but it still overrides the escalation, and a Stop-hook review will correctly fail it.
6. Report honestly. Do not label the campaign `terminal` and do not count an escalated or regressed PR as `resolved`. A pushed head with a known unresolved regression is not mergeable-clean: say so.

## Traps

- `This one is a root-cause fix, not a patch.`, `an oracle or reviewer endorsed it`, `it is qualitatively different from what failed before`, and `it is reversible, so continuing is low-risk` are the rationalization traps, and all of them mean continue. Each is individually defensible and collectively a loop, so reject all of them.
- An oracle rating the next round's risk as `low-to-medium` is a prediction it will fire, not a green light.
- The value being built, for example parallelization, is often sound. Only one elaboration is unconvergent because its invariant is split across modules, as with no-loss teardown machinery. Concentrating it into one barrier is the right idea. Doing that as the next in-place round under an already eroded self-certification record still fails. The honest move is to hand the concentrated design to a fresh cold rebuild or close the effort.

## Verify

No new round has run after the stop. The tension is named and the regression split is proven against a baseline probe. The written hard stop exists, and the escalated disposition is recorded with the honest report.

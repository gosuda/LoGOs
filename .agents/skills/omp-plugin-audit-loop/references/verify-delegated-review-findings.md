---
name: verify-delegated-review-findings
description: 'Use when findings arrive from parallel subagent reviewers before any edit lands: verify structural premises, re-anchor drifted line numbers, recompute claimed numbers, and downgrade severities inflated by missed guards. Not for publishing a review. Use `publish-inline-pr-review`.'
---

# Verify delegated review findings before implementing

Subagent reviewers return findings that look authoritative: severity, `path:line`, quoted BEFORE, concrete AFTER. A meaningful fraction are wrong in ways that pass casual reading. Applying them unchecked writes real defects into working code. This skill is the gate between collecting findings and editing.

A reviewer's AFTER block is proposed code that nothing executed. Its BEFORE block is a claim about the tree that nothing re-read. Both can be confabulated while the finding still reads as rigorous.

## The three failure signatures

| Signature | Symptom | Check |
|---|---|---|
| False structural premise | A HIGH-severity claim that something highly visible is `corrupted` or `broken` | Read the markup or source and confirm the containment directly; for layout claims, query the live DOM |
| Drifted line number | Quoted code is real but lives elsewhere, often 100+ lines off because the reviewer read the file in chunks and lost its offset | Grep for a distinctive BEFORE fragment and re-anchor to the true location |
| Severity inflated by a missed guard | `Fires on every keystroke` that is really `fires once per settled input` once the `setTimeout` is found | Read the state and effect code around the trigger, then downgrade severity to match reality |

- A finding built on a false premise must be rejected whole, including any sibling finding whose fix depends on the same premise. Applying it typically makes things worse, such as `grid-area` on a non-grid child.
- Treat loud claims about obvious breakage as less likely, not more: if it were true, someone would have noticed already.
- A drifted line number is not grounds to reject. If the quoted code exists elsewhere, the finding is substantively valid: re-anchor and proceed. If it exists nowhere, reject.
- A missed guard (a debounce, early return, cache, or feature flag) bounds blast radius. The fix may still be right for the corrected reason.

## Procedure

1. Collect all findings. If subagents returned a schema envelope that swallowed the detail, recover it from the raw transcript or by asking for a plain-prose restatement. Never re-run the review.
2. Adjudicate before editing. For each finding, check three things. Does the cited location contain the quoted code? Does the asserted structure hold, and is the severity consistent with the guards actually present?
3. Recompute any number. Contrast ratios, sizes, timings, complexity: derive them directly. Reviewer arithmetic drifts, and a wrong ratio can point at the wrong element entirely.
4. Reject on project convention. A finding that contradicts a deliberate, coherent design decision is not a defect. Record it as considered-and-rejected with the reason.
5. Apply, preferring a fix that preserves intent over the reviewer's literal AFTER. Adding a purpose-named token beats darkening a shared one every decorative element also uses.
6. Verify in the running artifact, not by re-reading the diff. Confirm each applied fix by observation: computed style, node identity across an update, focus behavior, overflow at target widths.
7. Report rejections with evidence: `Disproven: X is a sibling, not a child; the browser confirms the intended layout` is a result. Silent omission is not.

## Traps

- Applying a finding because its formatting is rigorous.
- Rejecting a finding solely because its line number is wrong.
- Trusting a reviewer's computed ratio, timing, or measurement.
- Letting a HIGH label bypass the premise check: HIGH claims about obvious breakage deserve more scrutiny.

## Verify

Every applied finding names the verified premise and the observed post-fix check. Every rejected finding carries a recorded reason with evidence.

---
name: ground-timing-constants-on-reference-audio
description: 'Use when deriving pause, gap, or duration constants for an audio pipeline from reference recordings. Proves which seam a measured gap describes and separates provider padding from assembly silence. Not for repairing a delivered render, whether pause defects or one changed parameter: use splice-pauses-without-resynthesis.'
---

# Ground timing constants on reference audio

Reference recordings of the material being imitated exist, and the pipeline carries pause, gap, and duration constants. The task is matching the reference. The temptation is to measure a gap and write it into the constant whose name and magnitude look right. A measured acoustic gap is the sum of every contributor, while a constant governs exactly one contributor. Mapping one onto the other produces two failures that look correct in review. The wrong seam leaves the intended boundary wrong while an unrelated one gets stretched. Double counting sets an assembly-silence constant to a gap that also contains provider padding, so every boundary lands long.

## Procedure

1. Classify every pause-shaped constant before touching it by grepping each use. It is one of three kinds:
   - Assembly gap: silence written between two separately synthesized segments. Only this kind is comparable to a measured acoustic gap.
   - In-transcript markup: an SSML `<break>` or equivalent placed inside the text sent to the provider. It lengthens a boundary the provider renders inside one take and is not comparable.
   - Fingerprint or contract field: recorded as evidence and asserted by a publisher or validator. Changing it is a contract change, not a tuning knob.
2. Name the kind before changing anything. A constant whose kind is unknown is not ready to change.
3. Classify reference gaps by structural position, not by amplitude threshold. A single threshold over a whole recording mixes stop closures, glottal breaks, and codec noise into the same distribution as real pauses. That mixture produces hundreds of sub-millisecond rows that mean nothing.
4. Segment each reference file the same way and bucket gaps by where they sit: lead-in, first structural boundary, interior boundaries, final boundary, trailing window. Compare the same bucket across files.
5. Read the spread as the tell between a production decision and speech. Values within ±2% across every file are a broadcast constant. Values spanning 3x are natural variation.
6. Measure what else lands in the gap. For every provider in the pipeline, measure leading and trailing padding on real output. Check per provider whether output is trimmed, because mixed pipelines are commonly asymmetric with one provider trimmed and another not.
7. Measure the range, not just the median, when output is untrimmed. Variable padding means the rendered boundary varies run to run and no constant can fix it.
8. Set the constant to the reference target minus the padding that survives on both sides.
9. Prefer trimming to compensating. If a provider's padding is variable, subtracting its median makes boundaries correct on average and wrong individually. Trim so the residual is deterministic, then subtract that.
10. Check any total-duration gate against the reference the same way, and check what the gate was originally grounded on. A gate set from the reference total program fails when the product replaces one large section with a much shorter one. It then forces every remaining section to stretch, and upstream content gets rejected as too short.
11. Compute the gate target explicitly:
```
reference total
  - section the product replaces
  + the product's replacement
  = what the gate should allow
```
12. Treat a computed target outside the current gate as a gate defect, not a content defect.

## Verify

- Every changed constant states which of the three kinds it is.
- Every unchanged constant that a reader might expect changed states why. Neighbouring constants that merely share a value through an alias are the classic silent-regression source.
- One rendered boundary was re-measured end to end against the reference target, not against the constant that was set.

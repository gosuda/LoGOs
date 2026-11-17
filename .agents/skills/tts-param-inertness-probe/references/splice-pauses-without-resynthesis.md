---
name: splice-pauses-without-resynthesis
description: 'Use when a delivered render needs repair without re-synthesizing it: inter-sentence, inter-turn, or inter-phrase pauses in an approved take, or one changed synthesis parameter. Splice verified silence or swap one segment behind a fidelity gate.'
---

# Splice pauses without re-synthesis

Pause defects in rendered speech are fixed by inserting silence into verified non-speech gaps, not by regenerating audio. Zero provider TTS cost, the take the operator already approved is kept, and tempo never changes. A provider with inert or erratic pause controls is a common trigger. One example ignores a `speed` setting and applies its pause tag non-deterministically.
The other repairable defect is one changed synthesis parameter on an already-delivered set: swap only the changed segment behind a fidelity gate (see Mode: parameter swap).

## When this beats re-synthesis

- The take's voice and prosody are already approved, and re-rolling risks a worse take.
- The TTS model ignores pause and speed controls or honors them erratically.
- Re-synthesis costs real money per call, or the pipeline splits sentences into separate calls and would reset prosody each sentence.
- A render path shipped each planned segment as one request and skipped the pipeline's own sentence expansion, so the tiers never reached the audio.

Do not use this to fix articulation rate. Silence changes rhythm, not speaking speed. If the complaint is too-fast speech, pauses will not fix it, so say so.

## Two gap classes, measured separately

Inside a take, the boundary is a quiet run within one WAV. Between takes, the boundary is the previous take's trailing quiet plus any assembly pause plus the next take's leading quiet. Both classes can be wrong at once, and repairing only the first leaves every speaker change tight. Enumerate both before reporting a count.

A planner default of `pause_after_ms: 0` is a default, not an instruction for no pause. A nonzero authored wait is an instruction: copy it unchanged.

## Procedure

1. Prove the defect first, never insert on impressions. From forced-alignment word timings, compute the gap at each sentence boundary, where word text ends with sentence punctuation, and the maximum gap within sentences.
2. Treat a boundary at or below the within-sentence maximum as the defect. The ear has no cue that a sentence ended. Also measure a certified or reference render of the same text to get the house target rather than inventing one.
3. For each boundary needing `target_gap_ms`, compute `insert_ms = max(0, target_gap_ms - current_gap_ms)`. Skip when it is 0. Never shorten a gap, because that would cut audio.
4. Convert the aligned gap between the previous end and the next start to frames. Find the longest run of frames whose absolute amplitude is below the silence ceiling. For example at -50 dBFS the ceiling for 16-bit audio is `32767 * 10**(-50/20)`, about 103.
5. Require a minimum quiet run of about 5 to 10 ms. With no qualifying run, record a refusal with a reason and do not force it. A boundary with no quiet at all is fused speech; padding around it leaves the fused syllables audible.
6. Splice `insert_ms` of digital zeros at the midpoint of that quiet run.
7. Record per insertion: source gap, insert ms, quiet-run length, measured quiet-run peak, and the ceiling it was compared against.
8. Apply insertions by rebuilding the sample array in one pass over sorted insertion frames. Never mutate in place while iterating, or later frame indices shift.
9. Re-align if the project's evidence contract expects alignment artifacts. It independently confirms the new gaps and an unchanged transcript.

## Mode: parameter swap

One synthesis parameter changes on an already-delivered paid render and the set must be re-delivered. Re-rendering everything is wrong twice: it spends calls on segments that did not change, and it redraws random seeds everywhere, so the requested change mixes with unrelated variation the operator cannot A/B. Rebuild only the changed segment.

1. Reconstruct the plan from the delivered per-sample manifest, never by re-running the upstream builder, which drifts with options and yields a different length. The manifest carries every index, segment id, input path, and hash; verify indices are contiguous over the plan length and fail closed otherwise. Resolve secondary inputs such as inter-segment pauses, cues, and silence from the path recorded in the manifest; fall back to a deterministic name in the source bundle, for example `{index:03d}_{segment_id}_pause.wav`, when the manifest path is unavailable; and hash-verify every reused input before use.
2. Fidelity-gate before any paid call: reassemble one existing sample from its recorded inputs and require the rebuilt artifact hash to equal the delivered hash. The gate is free and catches every wrong assumption about gain staging, ordering, normalization, and encoder settings at once. Expose it as `--gate-only` so it runs standalone, and abort spending nothing when it fails.
3. Synthesize only the changed segment, one call per sample, with distinct seeds so outputs stay distinct; everything else passes through byte-identically. Assert the new artifact hash differs from the delivered one, proving the change landed, and that reused counts equal plan length minus one. Assemble through the pipeline's own assembly and export path (Assembly and mastering).
4. Blind-label before any perceptual review: listeners anchor on parameter values embedded in filenames and rubber-stamp them. Copy candidates to `blind/clip-NN.wav` with a shuffled mapping, persist `blind_mapping.json`, and require an explicit `discriminated: bool` in the review schema. Treat `false` or all-equal scores as a failed review, not a verdict. Fire three reviewers with different tie-breaking weights, then unblind and aggregate by rank points plus best/worst votes.

## Rebuilding a fused take from clean takes

When one take fused several sentences and another run of the same campaign rendered those exact sentences separately, replace the fused take rather than pad it. Before substituting, prove per sentence that the request metadata matches field for field, that the concatenated transcripts equal the fused transcript once boundary whitespace is normalized, and that each source file still matches its recorded audio hash. Then concatenate the clean takes with the target gap between them.

## Assembly and mastering

Run the rebuild through the pipeline's own assembly and export functions, not a hand-rolled concatenation. Role-bus gain and program loudness normalization are part of how the delivered program was made; a raw take dropped into a mastered program is audibly louder or quieter than its neighbors.

Write the result to a sibling directory. The delivered render stays on disk for comparison and rollback.

## Integrity proof

1. Walk the same insertion plan over the output.
2. Assert each inserted block is all zeros.
3. Remove exactly those blocks.
4. Require the result to equal the original PCM byte for byte. Raise if it differs.

This proves no speech sample was altered, dropped, resampled, or time-stretched, which is stronger than re-alignment alone. When a take was replaced rather than padded, that segment is outside this proof: account for its frame delta separately instead of folding it into the inserted total.
In the parameter-swap mode this silence proof does not apply: the fidelity gate is the proof step. It reassembled an existing sample to the delivered hash before any paid call, the assertion that the new artifact hash differs proves the change landed, and reused segments pass through byte-identically.

## Verify

- New program duration minus old duration equals total inserted silence plus any replacement delta, exactly. Any other delta means something else changed.
- The program-wide silence distribution moves toward the reference. Compare medians before and after with a detector pass over both files.
- Transcript loss stays flat. A jump means the splice landed inside speech.
- Listen to short clips around repaired boundaries and around one refusal. A whole-file listen misses a corrupted junction; a targeted clip does not.

## Reporting

- State the measured before and after gaps, the amount inserted per boundary, and the quiet-run peak versus the ceiling.
- State that zero provider calls were spent.
- If a house pause tier already exists in the codebase, prefer it over an ear-picked value and say which was used.
- Report every refused boundary with its reason. A refusal is a finding, not a gap in the work.
- For a parameter swap, state calls spent versus calls avoided, that the fidelity gate matched, which segments are byte-identical, and any parameter recorded as known-inert. If approved audition values diverge from what the shipping code constant renders, say so explicitly: an approval against values production does not use is a silent regression.
- Report each duration gate separately. Restoring pauses lengthens the program, and a repair that satisfies one gate can break another. Never shorten a pause to land inside a window.

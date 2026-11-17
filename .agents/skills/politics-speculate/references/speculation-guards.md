# Speculation guards: hard gates and an audit

---

## Hard gates

These are non-negotiable. If a gate fires, halt.

1. **Political and structurally influential actors.** Officials, parties, corporations, lobbies, foreign states, influence organizations, and private individuals who hold structural influence (e.g., "think tank", "비선" [shadow power], "실세라인" [power brokers], or "funding" networks) only.
2. **No fabricated quotes.** Never invent a statement. Never assemble fragments to imply a meaning the speaker did not deliver. Never paraphrase as if quoting.
3. **No criminal-conduct claims without record.** Speculative alignment is not a charge of bribery, fraud, treason, or other criminal acts. Criminal characterizations require court filings, sworn testimony, journalistic reporting with sourced documents; at that level, the analysis routes out of `politics-speculate` into `politics`.
4. **No laundering.** Output marked `[speculation]` cannot be re-quoted later as fact. The marker travels with the claim. Stripping the marker is laundering.

If a speculative path requires violating any of these, the path has wandered out of the skill's scope. Stop, name the boundary, redirect to structural inference or to public-record analysis.

---

## Speculation-banner convention

Every output from `politics-speculate` begins with a banner. Two examples of acceptable banner text:

> [SPECULATION — politics-speculate skill]
> The following analysis generates hypotheses about hidden alignments among political actors. Named-entity claims are hypotheses, not findings. Each carries a falsification path. Do not quote any claim without preserving this marker.

> [SPECULATIVE NETWORK READING]
> Hypotheses below are inferences over public-record evidence; they are not established facts. Promotion to claim requires external corroboration outside this skill.

The banner is not a polite disclaimer. It is a contract with the reader: in exchange for the looser evidentiary standard, every output carries an explicit speculation tag.

---

## Conspiracy-pattern audit

Six red flags. If any fire during analysis, halt and downgrade.

1. **Unfalsifiable.** No observable could refute the hypothesis. Counter-evidence keeps getting re-interpreted as further confirmation. Symptom: the falsifier field is empty or describes an event that could not happen.
2. **Ever-expanding cabal.** The set of co-conspirators grows each time a new event needs explaining. Symptom: the actor list at the end of the analysis is longer than at the start, with no new evidence justifying the additions.
3. **Motivated explanation of all events.** Every news story fits the same story. Real political networks are heterogeneous and partial; ubiquity is suspicious.
4. **Ad-hoc immunization.** When evidence-against arrives, the hypothesis is rescued by a special-case modification rather than revised. Symptom: each modification reduces the hypothesis's testability.
5. **In-group epistemic closure.** All sources, all corroborators, all interlocutors share the hypothesis's prior. There is no external check. Symptom: every cited source appears in a single ideological ecosystem.
6. **Deception indicators.** The evidence-for set is too clean, too conveniently timed, or too perfectly confirmatory. Leaked documents appear at precisely the moment they would be most damaging. Sources with unusual access surface just when the narrative needs them. A pattern that looks like it was assembled for the analyst rather than discovered by the analyst is a potential signal of deliberate shaping. Symptom: the analyst cannot name a single piece of evidence that does not support the hypothesis.

Halt protocol: if any flag fires, stop the analysis, name the flag, and redirect to a tighter sub-question that does not trigger the flag, or hand off to the calibrated `../politics` skill for structural treatment without the speculative network claim.

---

## Pre-flight checklist

Before emitting any speculative output, verify:

- [ ] Speculation banner is present at the top.
- [ ] Every named-entity edge has a complete alignment-hypothesis card (no empty Evidence-against, no empty Falsifier).
- [ ] No fabricated quotes.
- [ ] No criminal-conduct claims without record.
- [ ] Conspiracy-pattern audit run; no red flags firing.
- [ ] Output is identifiable as speculation downstream; the marker cannot be silently stripped.
- [ ] Deception check: evidence-for is not too clean, too conveniently timed, or too perfectly confirmatory.

If any item fails, fix it before output. If any item cannot be fixed, the analysis is out of scope for this skill.

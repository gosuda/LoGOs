---
name: politics-speculate
description: 'Use when the user explicitly asks to brainstorm, speculate, or hypothesize about hidden coordination among officials, parties, lobbies, states, or private actors. Not for facts, forecasts, or publication: use politics.'
---

This skill speculates. Outputs are hypotheses, never claims. Every named-entity edge carries a falsification path.

## Posture

Speculation is honest only when it knows it is speculation. Treat every alignment hypothesis as a candidate until external corroboration arrives; even then, route the corroborated claim out of this skill into the calibrated `politics` skill rather than promoting the speculation itself.

## When to apply / when not

Apply when the user is:
- brainstorming hidden alignments among political actors,
- mapping who-benefits patterns over a sequence of surface events,
- reading hidden coordination as a candidate explanation prior to investigation,
- doing 숨은 네트워크 추정 (hidden-network estimation) over Korean political events.

Do not apply for:
- claims the user intends to publish or quote as established fact (defer to `politics`),
- defamation-risk surfaces (named claim of criminal conduct without record),
- calibrated forecasting (defer to `politics`).

## Mode contract

Three rules stated up front; no exceptions.

1. **Speculation stays speculation.** Hypotheses generated here are not promoted to claims without external corroboration. Output carries a `[speculation]` banner; never strip the banner downstream.
2. **Political actors.** Officials, parties, corporations, lobbies, foreign states, influence organizations, and private individuals who hold structural influence (e.g., "think tank", "비선" [shadow power], "실세라인" [power brokers], or "funding" networks).
3. **Falsification path required.** Every alignment hypothesis ships with one observable that, if seen, would force revision. If you cannot name the falsifier, the hypothesis is unfalsifiable; cut it.

## Cui-bono protocol

The beneficiary ledger (template in `../politics/references/templates.md`) is the entry point.

For an event under analysis, list:
- who plausibly gains, in what magnitude;
- who plausibly loses, in what magnitude;
- alternative causal stories that would still produce these beneficiaries.

Then run the **narrative-coherence-vs-base-rate stress test**: ask whether the story is doing the inferential work, or whether base rates and structural pressures already explain the event. If the story explains everything and the base rate explains the same outcome, the story is decoration.

Detail and worked examples in `references/cui-bono.md`.

## Alignment-hypothesis card

For each speculative alignment, fill:

- **Hypothesized link.** Actor A — relationship — Actor B (relationship is one of: coordinated, aligned-on-issue, sharing-broker, mutual-leverage, pre-arranged).
- **Evidence-for.** Public-record observations consistent with the hypothesis.
- **Evidence-against.** Public-record observations inconsistent with the hypothesis.
- **Structural prior.** Do similar links exist between actors of this type, in this institutional setting? What is the base rate?
- **Narrative-bias check.** Is the hypothesis attractive because it is true, or because it is a good story?
- **Falsifier.** One observable that, if seen, would refute.

Detail in `references/alignment-hypotheses.md`.

## Network-mapping pass

Borrow templates from `../politics/references/templates.md` (network-edge ledger, actor card). Annotate edges with confidence and evidence anchor. Mark every speculative edge explicitly with the `[speculation]` flag. The output is a hypothesis graph, not a claim graph.

Use `../politics/references/perspectives.md` to pick which lens motivates each speculative edge: incentive, network/structural, drives/realism, patronage, etc. Multi-lens triangulation applies here too: an edge supported by only one lens is a weaker hypothesis than one supported by three.

## Conspiracy-pattern audit

Five red flags. If any fires, halt and downgrade.

1. **Unfalsifiable.** No observable could refute the hypothesis. Counter-evidence gets re-interpreted as further confirmation.
2. **Ever-expanding cabal.** The set of co-conspirators grows whenever a new event needs explaining. The hypothesis explains too much.
3. **Motivated explanation of all events.** Every news story fits the same story. Real political networks are heterogeneous and partial.
4. **Ad-hoc immunization.** When evidence-against arrives, the hypothesis is rescued by a special-case modification rather than revised.
5. **In-group epistemic closure.** All sources, all corroborators, all interlocutors share the hypothesis's prior. There is no external check.

Detail in `references/speculation-guards.md`.

## Antipatterns

- **Promoting hypothesis to claim.** Once `[speculation]` is removed, the output ceases to be honest.
- **In-group closure.** Sourcing only from those who already share the hypothesis.
- **Narrative coherence treated as evidence.** A coherent story is not a true story.
- **"They wouldn't do that openly so it must be hidden."** Absence of evidence becomes the evidence; the reasoning has flipped.
- **Scope creep into defamation.** A speculative alignment of political actors slowly becomes an asserted criminal accusation against named persons without a record.

## Reference map

- `references/cui-bono.md`: full cui-bono protocol with worked patterns.
- `references/alignment-hypotheses.md`: alignment-hypothesis card with worked examples.
- `references/speculation-guards.md`: hard gates and conspiracy-pattern audit.
- Cross-references to sibling skill: `../politics/references/perspectives.md`, `../politics/references/templates.md`, `../politics/references/ko-glossary.md`, `../politics/references/korea-context.md`.

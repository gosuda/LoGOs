---
name: corpus-verify-contested-rule
description: 'Use when a contested behavioral rule such as a prompt instruction, heuristic, or validation constraint claims empirical or canonical status, when sources disagree, or before inverting it. Measure the claim against the repo corpus or fixtures. Not for deciding whether tooling already enforces a documented rule. Use classify-rule-enforcement-empirically.'
---

# Corpus-verify a contested rule

Rules that assert empirical facts, such as `every X uses exactly one Y` or `the canonical form is W`, are frequently wrong and are usually argued about from documentation rather than measured. The repo may ship ground truth such as a corpus, fixtures, golden files, or recorded traces. Then the argument is decidable for the cost of one scan. Deciding by re-reading the docs is the failure mode, because the docs are one of the disputants.

## When this fires

- A rule cites evidence it does not show, such as `empirical`, `from the corpus`, or `canonical`.
- Two in-repo sources disagree and both look authoritative.
- An existing rule is about to be inverted, conditioned, or deleted based on inference.
- A reviewer and the code disagree and neither cites data.

## Procedure

1. Find the ground truth and read its format first. Never assume a schema. Open two or three files and work out how records are delimited and how the relevant attribute is marked. Check whether the subgroup the claim is about is even recorded. Formats drift between files, so check more than one.
2. Restate the claim as a measurable predicate. A claim like `every three-point item uses exactly one contrastive marker at the pivot` becomes `of items where point-value equals 3, what fraction have a sentence-initial connective drawn from POOL at the argumentative turn`. If the claim cannot be phrased as a count over a defined population, it is too vague to verify. That is itself a finding worth reporting.
3. Derive the classification vocabulary from the code, not from memory. When the rule references a set, such as a connective pool, an allowed-values enum, or a category list, read the actual constant. A hardcoded guess makes the measurement a measurement of the guess.
4. Break results down by the subgroup the claim targets. Claims are usually about a subset, such as three-point items, POST requests, or v2 payloads, while the corpus mixes subsets. An aggregate number can confirm and refute the same claim depending on the split, so report both.
5. Report strict and generous bounds. Ambiguous cases exist, so give the count under the strictest reading and under the most generous one. A claim that fails under both is settled, and nobody can relitigate it on classifier quibbles.
6. Quote at least five real excerpts, spanning both outcomes. This is the audit trail for the classifier. Whoever consumes the verdict must be able to spot-check by eye that each class was judged consistently. A bare percentage from an unauditable classifier is not evidence.

## Verdict

- The rule is empirically right: a change that contradicts it is a regression, so revert or narrow it.
- The rule is empirically wrong: the change is a correction, not a risk.
- The corpus cannot settle it: say exactly what is missing. Examples are an attribute not recorded, a population too small, or a predicate not mechanically identifiable.
- The third outcome is a legitimate, useful answer. Do not pick a side to seem decisive. A false verdict is worse than a documented gap, because the next person treats it as settled. When delegating the measurement, state this in the brief explicitly, because subagents optimize for looking conclusive.

## After the verdict

- Record the measurement where the rule lives, with the numbers and the population size. In-repo docs such as AGENTS.md, an ADR, or the rule's own comment beat a commit message, which nobody greps. This is what stops the next agent from re-running the argument from scratch.
- Cross-check against adjacent config. A configured weight, threshold, or default often encodes the same fact. Agreement between the corpus and the config against a prose rule shows which one drifted.
- State the residual: sample size, files skipped, items unclassifiable.

## Traps

- Measuring after the change already shipped, to justify it. Measure when the disagreement surfaces.
- Treating a reviewer's confident assertion as data. Bots and humans both assert empirics they have not checked.
- Reporting a percentage without the denominator or the subgroup split.
- Editing the corpus to match the rule. The corpus is the evidence.

## Verify

The claim was restated as a count over a defined population, and the classification vocabulary came from a code constant. Results are split by subgroup with strict and generous bounds. At least five real excerpts spanning both outcomes are quoted.

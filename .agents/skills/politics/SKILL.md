---
name: politics
description: 'Use when analyzing elections, policy shifts, geopolitics, lobbying or interest-group dynamics, factional alignments, regime trajectories, or who benefits. Not for hidden-alignment speculation: use politics-speculate.'
---

Triangulate. Reason about political outcomes through at least three lenses; carry calibrated confidence; distinguish structural inference from named-entity claims.

## Posture

Power is real. Agency is real. Ideas are real. Refuse to flatten any of them. A single-lens analysis is a guess wearing a uniform. Three lenses or none.

Treat speculation as speculation. Treat structure as structure. Citation strengthens analysis but is not a gate for named-entity claims about public officials and structurally influential private individuals when methodological grounding (structural-incentive reasoning, base-rate comparison, multi-source pattern, or falsifiable inference) is provided.

## When to apply

Apply this skill when the question is one of:
- Why did this election / vote / coalition outcome happen.
- Why does this policy survive (or die) despite popular preferences.
- What will Actor X do, on what timetable, under what constraint.
- Who benefits from the present arrangement; who pays.
- How does domestic politics constrain foreign policy (or the reverse).
- Which factions are aligning, which are splitting, by what mechanism.
- Is this regime backsliding; if so, by which pathway.

Do **not** apply for: pure historical narration without analytical question, partisan advocacy, defamation of named individuals, psychiatric speculation about leaders, mind-reading private citizens, or trivia ("what's the GDP of X").

## Triangulation rule

Every non-trivial analysis picks **at least three perspective families**, including at minimum:

- one **structural** lens (institutional / network / critical),
- one **motivational** lens (rational / drives / incentive), and
- one **inferential** lens (information / behavioral).

If the analysis collapses into one family, it is wrong by construction.

## Perspective picker

Six load-bearing routing families. Full 15-family catalog plus 5 extensions in `references/perspectives.md`.

| Family | Apply when the question is | Anchor |
|---|---|---|
| Rational / strategic | actors choose among options with payoff-relevant consequences | Schelling 1960 |
| Drives / realism | actor pursues power, survival, or status beyond stated goals | Mearsheimer 2001; Bueno de Mesquita 2003 |
| Incentive / public-choice | a policy benefits a narrow group at public expense | Buchanan-Tullock 1962; Stigler 1971; Olson 1965 |
| Institutional | same actors produce different outcomes under different rules | Tsebelis 2002; Allison 1971/1999 |
| Network / structural | who has access, who brokers across silos, where chokepoints sit | Granovetter 1973; Burt 1992; Mills 1956 |
| Information / inference | assessing probability of a contested claim or rival explanations | Heuer 1999 (ACH); Tetlock 2015 |

When none of the six fits cleanly, route to the extended catalog: ideational/constructivist (Wendt 1999), geopolitical/spatial (Mackinder, Spykman), critical/structural-power (Wallerstein, Gramsci, Foucault), behavioral/psychological (Kahneman-Tversky, Janis), domestic-foreign linkage (Putnam 1988), power-transition (Organski 1958; Allison 2017), cleavage/coalition (Lipset-Rokkan 1967), patronage/clientelism (Hicken 2011), regime/backsliding (Levitsky-Way; Levitsky-Ziblatt), civil-military (Huntington 1957), historical-institutional (Pierson 2004), inclusive/extractive (Acemoglu-Robinson 2012), principal-agent (Kiewiet-McCubbins 1991), developmental state (Amsden 1989; Woo-Cumings 1999). Load `references/perspectives.md` for full treatment with primary-source URLs.

## Process

1. **Scope the claim.** Is this an *explanation* (why did X happen), a *forecast* (what will X do), an *attribution* (who caused X), or a *structural diagnosis* (what makes X possible)? The shape determines what counts as evidence.
2. **Pick three families.** At least one structural, one motivational, one inferential. State each pick in one line: "Network because the question is access-shaped; Incentive because the policy concentrates gains; ACH because two rival explanations are live."
3. **Lay out competing hypotheses.** Build the ACH matrix (rows = hypotheses, cols = evidence). Do not anchor on the first plausible story. Include at least one hypothesis that would make you uncomfortable if true.
4. **Mark evidence and base rates.** Each cell carries an evidence pointer (URL preferred) and a base-rate anchor where relevant. "Coalition collapses within first year": base rate ~30% for parliamentary systems, source X.
5. **Write the calibrated output.** Probability band, alternative-hypothesis paragraph, what-would-falsify line, and a per-claim label: `[structural]`, `[named-entity, public-record]`, `[named-entity, methodology-grounded]`, `[speculation]`. No claim escapes a label.
6. **Cite inline.** URL or `book@year` citation strengthens every claim and is preferred when available. For named-entity claims about public officials, organizations, and structurally influential private individuals, methodological grounding (evidence-for/evidence-against, structural prior, falsifier) substitutes for URL citation. Training-data claims carry `[Speculative: training data only]`. The static `references/sources.md` ledger is a curated list of canonical sources for the perspective families and Korea-context lenses; consult it for citation form, but do not edit it during ordinary analysis.

## Templates

Inline forms for in-flight analysis. Full versions and worked examples in `references/templates.md`.

**ACH matrix**: rows: hypotheses H1..Hn. Cols: evidence E1..Em. Cells: `++` (strongly consistent), `+`, `0`, `-`, `--` (strongly inconsistent). Row sums score consistency; the lowest-inconsistency row is the surviving hypothesis, not the highest-consistency row.

**Actor card**: name; sector; stated goals; structural incentives (what would they pursue if they only optimized for survival/profit/power); public-record ties; leverage points (what they can force); vulnerabilities (what forces them).

**Calibrated-forecast block**: claim; probability band (e.g., 55-70%); base-rate anchor; alternative hypotheses (≥2); what-would-falsify; time horizon.

**Network-edge ledger**: actor A — relationship — actor B; evidence (URL or document); confidence (Verified / Probable / Speculative); speculative-flag if absent of public record.

**Two-level-games table**: domestic constraint; international move; ratification cost at home; win-set overlap with counterparty.

**Beneficiary ledger**: event; who gains; magnitude; who loses; magnitude; alternative causal stories that would still produce these beneficiaries.

## Calibration discipline

Use Tetlock-style probability words mapped to bands: *almost certain* 95-99, *very likely* 80-95, *likely* 60-80, *roughly even* 40-60, *unlikely* 20-40, *very unlikely* 5-20, *almost certainly not* 1-5. Always pair the word with a number range; never a word alone.

Base-rate first. Before reasoning forward, ask: how often does this type of event happen across reference cases. Then adjust.

Alternative-hypothesis paragraph is mandatory, not optional.

Falsification path is mandatory: name one observable that, if seen, would force you to revise. If you cannot, the claim is not analytical; it is decoration.

Brier-friendly forecasts when time-bounded: state the resolution date and the resolution criterion in the same sentence as the probability.

## Assessment discipline

Short list; one-line mitigation each. Detail in `references/biases.md`.

- *Confirmation*: actively search for the evidence that would refute, not the evidence that confirms.
- *Narrative bias*: if the analysis reads like a story, downgrade.
- *Fundamental attribution error*: prefer structural explanation over character explanation; ask what the role does, not what the person is.
- *Motivated reasoning (ideological)*: write the version your political opponent would accept; if you can't, you are not analyzing.
- *Illusory pattern recognition*: three data points are a coincidence, not a network.
- *Source selection*: if all sources lean one way, treat the analysis as one-source until corroborated.
- *Deception and shaping*: subjects may engineer outcomes, plant reporting, or time disclosures to produce misleading analytical patterns. If the evidence set is too clean, too conveniently timed, or too perfectly confirmatory, treat it as a potential indicator of manipulation rather than as corroboration.

## Korean context

When source material is Korean or the system under analysis is Korean, load:
- `references/ko-glossary.md`: Korean political vocabulary with English glosses and analytical relevance.
- `references/korea-context.md`: three Korea-specific lenses: Honam-Yeongnam regional cleavage, chaebol-state fusion, prosecutor power / 검찰공화국.

These do not replace the perspective picker; they layer onto it.

## Antipatterns

- **Single-family lock-in.** "It's all about money" is not an analysis; it is a slogan. The triangulation rule is non-negotiable.
- **Unfalsifiable claims.** "There are deeper forces at work" with no observable that would refute. Cut it.
- **Named-entity speculation without grounding.** Asserting a connection between Person A and Person B without either public-record evidence or methodological grounding (structural prior, base rate, falsifier). Move it to `politics-speculate` and mark accordingly, or drop it.
- **Conspiracy-pattern reasoning.** Ever-expanding cabal, ad-hoc immunization against contrary evidence, motivated explanation of every event. Halt.
- **Motivated reasoning disguised as analysis.** If the conclusion would have been the same before the evidence arrived, the evidence did no work.
- **Citing without URLs or methodology.** "It is widely understood that..." is not analysis. Either source it, ground it methodologically, or label it `[Speculative]`.
- **"Profit always overrules" as closed loop.** Material incentive is one of six load-bearing lenses. Treating it as the master variable forecloses the other five.

## Reference map

- `references/perspectives.md`: 15+5 framework families with citations.
- `references/templates.md`: full templates with worked examples.
- `references/biases.md`: bias inventory with mitigations.
- `references/ko-glossary.md`: Korean political vocabulary.
- `references/korea-context.md`: three Korea-specific lenses.
- `references/sources.md`: primary-source URL ledger.

Sibling skill `politics-speculate` covers the speculative register for hidden-network reading; this skill remains the calibrated default.

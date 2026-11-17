# Templates: analytical artifacts

Six load-bearing templates. Use them as forms; fill them; do not narrate around them. Each template is followed by a worked micro-example.

---

## ACH matrix (Analysis of competing hypotheses)

Rows are hypotheses. Columns are evidence. Cells score consistency: `++` strongly consistent, `+` consistent, `0` neutral, `-` inconsistent, `--` strongly inconsistent. The surviving hypothesis is the one with **fewest inconsistencies**, not most consistencies.

| Hypothesis | E1 | E2 | E3 | Inconsistencies |
|---|---|---|---|---|
| H1 | + | 0 | -- | 1 |
| H2 | ++ | + | + | 0 |
| H3 | 0 | -- | + | 1 |

**Worked micro-example.** Question: why did Party A break the coalition?
- H1: ideological repositioning ahead of next election.
- H2: leadership rivalry inside Party A.
- H3: pressure from external donor.

Evidence: E1 (public statements blame ideology), E2 (leak of internal memo about leadership feud), E3 (donor disclosure filings show no recent shift). Cell scoring shows H2 with 0 inconsistencies; the leadership-rivalry hypothesis survives, even though H1 has the most public-statement support.

---

## Actor card

| Field | Content |
|---|---|
| Name | actor or organization |
| Sector | state, party, regulator, lobby, NGO, conglomerate, foreign state |
| Stated goals | what the actor publicly claims to pursue |
| Structural incentives | what the actor would pursue under bare survival/profit/power optimization |
| Public-record ties | filings, votes, donations, board memberships, statements |
| Leverage points | what the actor can compel or block |
| Vulnerabilities | what compels or blocks the actor |

**Worked micro-example.** Name: Korea Federation of Banks. Sector: industry lobby. Stated goals: "sound financial system." Structural incentives: limit non-bank entry; preserve interest-margin floor. Public-record ties: regular meetings with Financial Services Commission; testimony at National Assembly committee hearings. Leverage: aggregated lending decisions; political donations within disclosure limits. Vulnerabilities: deposit-insurance dependence; consumer-protection scandals.

---

## Calibrated-forecast block

| Field | Content |
|---|---|
| Claim | the proposition being forecast |
| Probability band | numeric range (e.g., 55-70%) |
| Base-rate anchor | how often this kind of event happens across reference cases |
| Alternative hypotheses | at least two |
| What would falsify | one observable that, if seen, forces revision |
| Time horizon | resolution date and resolution criterion |

**Worked micro-example.**
- Claim: governing coalition retains majority in next general election.
- Probability band: 45-60%.
- Base-rate anchor: incumbent parliamentary coalitions in OECD democracies retain majorities at ~50% rate over the past two decades.
- Alternative hypotheses: (a) opposition realigns and wins by margin; (b) third-party fragmentation hands plurality without majority.
- What would falsify: opposition unification announcement before election.
- Time horizon: by 2026-04-15, evaluated against official election commission tally.

---

## Network-edge ledger

| Actor A | Relationship | Actor B | Evidence | Confidence | Speculative-flag |
|---|---|---|---|---|---|
| ... | ... | ... | URL, document, or methodology-grounded | Verified / Probable / Speculative | yes/no |

**Worked micro-example.**

| Ministry of Trade | regular consultation | Federation of Industries | published meeting minutes 2025-09-12 | Verified | no |
| Ministry of Trade | informal alignment | Party A trade committee | inferred from policy-vote correlation | Probable | yes |

---

## Two-level-games table

| Domestic constraint | International move | Ratification cost at home | Win-set overlap with counterparty |
|---|---|---|---|
| ... | ... | ... | ... |

**Worked micro-example.**

| Domestic constraint | International move | Ratification cost | Win-set overlap |
|---|---|---|---|
| Agricultural lobby blocks tariff cuts | Bilateral FTA proposed | High; rural-district legislators defect | Narrow; overlap exists only if FTA carves out agriculture |

---

## Beneficiary ledger

| Event | Beneficiary | Magnitude | Loser | Magnitude | Alternative causes |
|---|---|---|---|---|---|
| ... | ... | small / medium / large | ... | small / medium / large | other plausible explanations |

**Worked micro-example.**

| Event | Beneficiary | Magnitude | Loser | Magnitude | Alternative causes |
|---|---|---|---|---|---|
| Sudden regulator turnover | incumbent industry leaders | large | new entrants | medium | retirement cycle; political appointment cycle; unrelated personal scandal |

The ledger is not a who-did-it. It is a who-gains. A beneficiary list is consistent with both deliberate causation and coincidence; the alternative-causes column is what keeps the ledger honest.

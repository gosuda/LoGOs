---
name: forecast-with-falsifiable-predictions
description: 'Use when asked to predict the future of coding agents, harnesses, or tooling. Ground predictions in local environment state plus live benchmark data, then write falsifiable, dated claims with named falsifiers.'
---

# Forecast with falsifiable predictions

Produce a forecast the reader can check, not a mood. Three moves, in order.

## 1. Ground locally

Read the environment you are forecasting about, not the general internet:

- Directory listing of the agent root (`~/.omp/agent` or equivalent): skills, rules, agents,
  extensions, config, databases.
- Recent git history: `git --no-pager log --oneline -25`. Commit cadence and subject style show
  where effort actually flows.
- Managed-skill creation timestamps: the newest entries name the current frontier of pain.

The local state is the strongest evidence. A harness with 330+ rules, 30+ managed skills, and
dozens of specialist agents has already absorbed what the public conversation calls cutting edge.

## 2. Ground externally

Two searches minimum, run in parallel:

- Benchmark state (SWE-bench Verified, Terminal-Bench, DeepSWE, multimodal/multilingual splits).
- Harness survey (which CLIs exist, which are open source, what versions ship).

Prefer primary leaderboards over comparison blog posts. Note the date on every figure; a number
from five months ago in a fast-moving field is noise.

## 3. Write falsifiable claims

Each prediction gets: the claim, the horizon, the falsifier.

Format per item:

- Claim: one sentence, a specific observable.
- By when: a date or version boundary, never "soon".
- Falsifier: the observation that proves it wrong. If you cannot name one, the claim is
  commentary, not a prediction; cut it.

Rules:

- No hedging verbs. "Consider", "might", "could see" mark an unexamined claim.
- No category claims you cannot price. "Agents get better" is not a forecast.
- Separate what the local evidence supports from what the external evidence supports; mark the
  rest as inference.
- Order by consequence, not by confidence. The reader wants the expensive surprise first.
- End with implications for the local environment: what to do differently in the next quarter.

## Worked example of a good claim

"By 2027-Q2, the terminal harness is a commodity and the durable asset is the instruction
layer: rules, skills, and gates. Falsifier: a harness ships a model that obeys repo-local rules
without any external instruction files, verified on an unmodified repo checkout."

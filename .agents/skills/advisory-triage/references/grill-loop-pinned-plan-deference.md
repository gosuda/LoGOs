---
name: grill-loop-pinned-plan-deference
description: 'Use when running a review-fix loop over a plan-approved change-set with pinned assumptions. Treats pinned semantics as settled decisions: contradiction is not an issue, extension is a scoped fix, ambiguity is a user question. Not for pinning one declined finding with a regression test: use `adjudicate-contested-review-finding`.'
---

# Defer to plan pins during a review-fix loop

A diff under review may implement an approved plan whose assumptions were pinned deliberately. Treating a pinned decision as a finding reopens a settled choice and produces reviewer churn.

## Procedure

1. Read the plan's assumptions or contingencies section before the resolve gate and extract every verbatim pin, such as `pinned`, `per explicit choice`, `deliberate`, `accepted`.
2. Route a finding that contradicts a pin to `NOT AN ISSUE` with a recorded reason citing the pin. Never auto-fix it, no matter how defensible the hardening looks.
3. Route a finding that extends a pin's stated purpose to a case the pin's mechanism misses to `VALID`. Scope the fix to the pin's purpose and boundary, never wider.
4. Route a finding to `NEEDS CLARIFICATION` when the plan genuinely may not have weighed the tradeoff, and state the tradeoff once. The user reverses pins, not the agent.
5. State each consciously kept pinned gap once in the final report as a user-reversible decision, such as `case-sensitive per your pin; say the word to flip to /i`. Never bury it in a below-floor list.
6. Put the pins in the PR body as an `Intentional behavior (please don't re-flag)` section so later reviewers do not repeat the churn.
7. Verify any provenance claim in PR text against the plan's own words before shipping it.

## Traps

- Wider-than-pinned extension fix: the mechanism checks escapes while the pin guards in-tree reads from silent symlink redirection, so an in-tree alias slips through. Keep the alias check in-tree because out-of-tree inspection is pinned off.

## Verify

Every finding routed against a pin carries a recorded reason. Each kept pinned gap appears once in the final report, and the PR body lists the pins.

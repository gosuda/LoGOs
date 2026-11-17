---
name: audit-tests-when-flipping-production-default
description: 'Use when changing a production default constant that tests reference, such as a preset, mode, model, threshold, or flag. Classify every test site by role and repair the mutation tests the flip neutered. Not for literal strings produced in one place and matched in another: use test-llm-prompt-literal-contracts.'
---

# Audit tests when flipping a production default

Changing a default constant looks like a one-line edit, and the damage lives in the test suite. Tests referencing the old value split into two populations that need opposite treatment, and green tests hide both failures.

## Procedure

1. Flip the constant, run the suite, and read every failure before fixing anything. Collect the failures first: the population matters more than any single case.
   ```bash
   set -o pipefail   # a bare | tail masks the runner's exit code
   grep -rn '"old_value"' tests/ | tee /tmp/sites.txt
   ```
2. Classify each site by role, not by whether it failed, using the table below.
3. Repair expectations as independent literals and repoint mutation inputs to a value that is still wrong, per the rules below.
4. Grep the new value across negative-path tests to find the rejection cases the flip just neutered:
   ```bash
   grep -rn '"new_value"' tests/ | grep -iE 'wrong|stale|reject|invalid|mutat'
   ```
   These keep passing for the wrong reason: before the flip `"b"` was wrong and proved rejection, after the flip it is correct and mutates nothing. Repoint each to a value that is still invalid, often the old default.
5. Prove the repaired negatives still bite: a rejection test just edited is unproven until it fails without its guard. Revert the validator branch, confirm the test fails, and restore. The confirm-red loop is `prove-test-fix-not-just-green`.
6. Sweep the documentation that pins the value:
   ```bash
   grep -rn 'old_value' --include='*.md' . | grep -v CHANGELOG
   ```
   A default is usually named in contract docs too (`AGENTS.md`, ADRs, operator contracts, API reference). Code and tests agreeing while the binding doc states the old value is the worst outcome, because the doc is what the next agent trusts.

## Classify each site by role

| Role | What it does | Fix |
|---|---|---|
| Expectation | asserts the produced payload or config carries the default | update to the new literal |
| Negative or mutation input | injects a wrong value to prove rejection | change to a value that is still wrong |
| Explicit non-default input | passes the old value deliberately as an alternate | leave alone |

## Rules

- An expectation stays an independent literal the implementation cannot move. An expectation that reads the constant it verifies asserts `x == x` and cannot notice an accidental flip:
  ```python
  # WRONG: tautology. Cannot fail when the default changes by accident.
  assert payload["preset"] == module.SOME_DEFAULT

  # RIGHT: an independent literal the implementation cannot move.
  assert payload["preset"] == "b"
  ```
- When the contract is that the consumer sees exactly what the producer emits, keep the independent literal. Add a second assertion comparing it to the producer as a drift detector. Never replace the independent literal with the implementation constant alone.
- Using the constant as an input is fine: only expected values must stay independent.

## Traps

- A default flip where no test failed: expectations are probably already tautological.
- A negative-path test whose injected value equals the current production value.
- A diff showing an expected value replaced by an imported constant.
- Piped gate commands without `set -o pipefail`, hiding a nonzero exit.
- Grep false positives: `preset.*normal` also matches `text_normalization` on the same line, so read the matched line before editing.

## Verify

Every site is classified and every expectation is an independent literal. Every repaired rejection test has been watched fail against a reverted validator. No doc pins the old value.

---
name: audit-delegated-code-restructure
description: 'Use when a subagent fixer, codemod, or autofix rewrote an existing function instead of adding one. Diff the removed lines and tick off each old effect, because green gates cannot see a dropped statement. Not for reviewing prose a bulk edit rewrote: use verify-delegated-prose-rewrite.'
---

# Audit a delegated code restructure for dropped statements

A fixer told to restructure one block replaced an order-type block and deleted the `quantity`, `price`, and `stopPrice` lines living inside it. Formatting, two lint lanes, and the full test suite passed while the order path could no longer place an order. Green gates prove the code compiles and behaves as tested. They say nothing about a statement that vanished from a function whose output no test asserts.

## When it applies

- A subagent, codemod, or autofix bot rewrote an existing function body rather than adding a new function.
- The change description contains `restructure`, `replace the block`, `collapse`, `unify`, or `extract`.
- The function builds a collection that crosses a boundary: request params, a serialized map, a config struct, an argv vector, a header set.
- Skip the audit for pure additions and single-line edits.

## Procedure

1. List the restructured functions from the fixer summaries. Do not trust the summary's file list alone: a fixer that only touched one file often edited a caller.
   ```bash
   git --no-pager -c diff.external= diff --no-ext-diff <base> -- <file>
   ```
   The `-c diff.external=` matters wherever difftastic is the configured diff driver. The plain form emits no hunks and no `-` lines, so a deletion audit reads as no changes.
2. Diff the removed lines, not the diff:
   ```bash
   git --no-pager -c diff.external= diff --no-ext-diff <base> -- <file> \
     | grep '^-' | grep -v '^---'
   ```
3. For each removed line answer one question: does an added line do this same work? The test is whether this specific effect survived, not whether the new code is better. A moved line is fine. A vanished one is the bug.
4. Expect the deletion to hide inside a legitimately-replaced region. Dropped lines are rarely adjacent to the intended change: they sit inside the block the fixer swallowed.
5. When the diff is large, compare the pre-change body directly:
   ```bash
   git --no-pager show <base>:<file> | sed -n '<start>,<end>p'
   ```
   Enumerate the old body's effects, every field set and key inserted and branch taken, and tick each one off against the new body.
6. Pin the output, then mutation-check the pin, because nothing asserting the function's output is the root cause that made the restructure possible:
   - Assert every key the function must produce, per input shape.
   - Assert the keys it must not produce: a market order carrying a price is as wrong as one missing a quantity.
   - Delete the restored block, confirm the test fails, and restore. The confirm-red loop is `prove-test-fix-not-just-green`.

## Rules

- This is not a general diff review. It answers one question: whether the rewrite lost an effect. It earns its run because that answer is invisible to every automated gate already run.

## Traps

- Missing `-` lines under a configured diff driver: disable the driver with `-c diff.external=` before any deletion audit.
- Trusting the fixer's file list: enumerate from the diff itself.

## Verify

Every removed line is matched by an added line doing the same work or is recorded as a dropped effect in the report. The output-pinning test exists and has been watched fail under the block deletion.

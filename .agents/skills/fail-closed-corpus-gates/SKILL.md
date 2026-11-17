---
name: fail-closed-corpus-gates
description: Use when writing shell or just recipes that compare binaries over a corpus and skip rejected inputs.
---

# Fail-closed corpus gates

A corpus gate runs a per-file check and skips files the tool rejects. Each trap below lets the gate pass with nothing checked.

## Traps and fixes

1. **Skip on any non-zero exit.** `tool check "$f" || exit 0` also skips on a missing binary (127) or a crash.
   Fix: read the code and branch three ways.
   ```bash
   tool check "$f" >/dev/null 2>&1; status=$?
   case "$status" in 0) ;; 1) exit 0 ;; *) echo "gate: check failed with exit $status: $f"; exit 1 ;; esac
   ```
   Use the tool's documented reject code, not "non-zero".

2. **Comparing two failing commands.** `cmp <(a) <(b)` and `test "$(a)" = "$(b)"` both pass when `a` and `b` fail alike with empty output.
   Fix: one assignment per command so `set -e` sees each status.
   ```bash
   a_out="$(a)"; b_out="$(b)"; test "$a_out" = "$b_out"
   ```
   Inside `cmp <( ... )`, append `; echo "exit=$?"` to each side so the status is compared too.

3. **A skipped test.** A test that skips when its binary path variable is unset passes the gate. Make it fail with a message naming the recipe to run.

4. **`xargs` status lost.** Print the file count and the `xargs` status, then `test "$status" -eq 0`.

## Prove the gate can fail

Run each control once, on a scratch export, never the live tree:
- Move the binary away: the gate must exit non-zero.
- Apply a one-line behaviour mutation to one implementation: the gate must report differing files.

Record the command, the exit code, and the count of differing files beside the claim that the gate works.

## Snapshot hazard

Gate on an export of HEAD plus the files under review. A copy of a live tree that workers are editing mixes two states, and its failures are not evidence about either.

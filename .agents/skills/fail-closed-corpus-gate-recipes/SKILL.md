---
name: fail-closed-corpus-gate-recipes
description: "Use when writing shell or just gate recipes that loop over corpus files, skip rejected inputs, or compare two binaries' output."
---

# Fail-closed corpus gate recipes

A gate that iterates over files and compares tool outputs passes silently when a binary is missing or crashes, unless each of these traps is closed.

## Traps and fixes

1. **Skip on any non-zero exit.** `tool check "$f" || exit 0` treats a missing binary (127) or a crash (2, 101, 139) as "input rejected" and skips the file.
   Fix: read the code and branch three ways.
   ```bash
   tool check "$f" >/dev/null 2>&1; status=$?
   case "$status" in 0) ;; 1) exit 0 ;; *) echo "gate: check failed with exit $status: $f"; exit 1 ;; esac
   ```
2. **Comparison through process substitution.** `cmp <(a --version) <(b --version)` succeeds when both commands fail with empty output; `set -e` and `pipefail` do not see inside `<( )`.
3. **Comparison through command substitution in `test`.** `test "$(a)" = "$(b)"` also succeeds when both fail the same way.
   Fix for 2 and 3: one assignment per command, so `set -e` stops on failure.
   ```bash
   va="$(a --version)"; vb="$(b --version)"; test "$va" = "$vb"
   ```
4. **Byte comparison of two engines.** Append the exit code to each stream (`cmd; echo "exit=$?"`) so equal output with different status differs, then still require the reference engine to succeed on accepted input before comparing. Two engines that crash identically must not count as parity.
5. **Parallel fan-out.** After `xargs -P`, print the file count and the xargs status, and `test "$status" -eq 0`. Check that the number of result lines equals the number of input files when results are collected.

## Negative control (run once per gate)

Move the binary away, run the gate on a one-file list, and observe a non-zero exit; restore the binary and observe exit 0. A gate that never failed proves nothing.

## Related gate hygiene

- Run export and gate in one command; parallel batches race on a shared export directory.
- Do not gate a staged copy taken while a worker is still copying files back: code and test expectations end up from two states.

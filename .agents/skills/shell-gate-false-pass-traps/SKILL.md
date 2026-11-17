---
name: shell-gate-false-pass-traps
description: Use when writing shell or Justfile gate recipes that compare outputs of binaries or skip rejected inputs.
---

# Shell gate false-pass traps

A gate recipe that compares tool outputs can pass with nothing checked. Check each trap before you trust a new recipe.

## Traps

1. **Skip on any non-zero exit.** `tool check "$f" || exit 0` treats a missing binary (127) or a crash (2, 101, 139) as "input rejected". Read the code:
   ```bash
   tool check "$f" >/dev/null 2>&1; status=$?
   case "$status" in 0) ;; 1) exit 0 ;; *) echo "gate: check failed with exit $status: $f"; exit 1 ;; esac
   ```
2. **`test "$(a)" = "$(b)"`.** The exit status of a command substitution inside `test` arguments is discarded. Two failing commands print the same empty text and compare equal. Assign first, under `set -e`:
   ```bash
   a_out="$(a --version)"; b_out="$(b --version)"; test "$a_out" = "$b_out"
   ```
3. **`cmp <(a) <(b)`.** Process substitution hides both exit codes; two missing binaries compare equal. Append the status to each stream, `<(a; echo "exit=$?")`, and add a separate check that the reference command exits with an accepted code.
4. **Tests that skip when the binary path variable is unset.** Make them fail with a message that names the recipe to run.
5. **`xargs -P` fan-out.** Print the file count and the `xargs` status, and fail unless the status is 0. Check that the produced row count equals the input count.

## Negative control

Run the recipe once with one binary moved away and once with a one-line mutation in one implementation. Observe a non-zero exit both times, then restore. A recipe that never failed proves nothing.

## Staged gate copies

Take the staged copy only when no worker is copying files back. A copy taken mid-handoff mixes two states and gives failures that are not evidence.

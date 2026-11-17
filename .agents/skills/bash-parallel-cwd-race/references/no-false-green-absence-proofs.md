---
name: no-false-green-absence-proofs
description: "Use before recording any absence-shaped evidence claim (zero matches, empty set, \"not found\", \"no conflict\") from a shell pipeline: prove the producer command succeeded and its output is non-empty, and never suppress stderr before an absence claim. Also covers this harness's silent-cd trap: drive git with git -C and the bash cwd parameter."
---

# No false-green absence proofs

An absence claim ("zero matches", "nothing found", "clean") is only evidence when the producer command ran successfully and produced real output. A pipeline like `cmd 2>/dev/null | grep -c X` returns `0` both when X is truly absent AND when `cmd` itself failed (bad flag, wrong path, missing tool) and emitted nothing. Suppressed stderr hides the failure, and the zero gets recorded as proof.

## Procedure

1. Run the producer once with stderr visible and a shape check: `cmd | wc -l` (or `head -3`) must show non-empty, real output before any absence claim from it.
2. Capture exit codes unmasked: `cmd | grep -c X; echo GREP_EXIT=$?` and record the producer's own exit (`${PIPESTATUS[0]}`) alongside the grep result.
3. For flag-bearing commands (cargo, gh, git), first confirm the flag exists on this toolchain: one stderr-visible run; `error: unexpected argument` = the flag is invalid, and any prior "0 matches" from it is a false green — retract it wherever it was recorded (reports, PR bodies, ledgers).
4. Record evidence as labeled command -> result pairs. Never store a bare number.
5. If a false green already shipped (e.g. in a PR body), correct the artifact explicitly with a retraction line naming the defective command; do not silently replace it.

## Harness traps on this host

- The persistent shell's `cd` FAILS SILENTLY (`__zsh_like_cd` defect): commands run in the previous cwd. Never trust `cd`; use the bash tool's `cwd` parameter or `git -C <path>`. A commit once landed on the wrong checkout because of this.
- Bash output truncates long lines; re-read tails of long findings with a byte slice (`cut -cN-M`) instead of trusting one display.

---
name: cli-gate-verification
description: 'Use when proving a build, test, lint, or format gate green before a done claim: capture exit codes without pipes, read full output, and recognize ocamlformat warning-50 failures. Covers the dune runtest trap catalog and the workstation gate recipe with PG URLs and install-tree checks.'
---

# Verify CLI gates with real exit codes

Use when a build, test, lint, or format gate must be proven green before a completion claim, especially after any prior "green" verdict was read through a pipe.

## The core mistake

`cmd | head -5; echo $?` prints the exit code of `head`, not of `cmd`. `cmd | grep -c x; echo $?` prints grep's code (1 on zero matches). Any pipeline masks every element's status except the last. This produced a false "fmt gate green" claim that survived multiple review rounds because every re-check used the same masked pattern.

## Procedure

1. Run the gate with output redirected to a file, never through a filter:
   `opam exec -- dune build @fmt >/tmp/gate.out 2>&1; echo "EXIT=$?"`
   The `$?` on its own command line is the gate's real status.
2. Read the full output file, not a tail. Classify every line matching error patterns by hand: suite names, executable paths, and test-case titles match "error" grep patterns benignly.
3. Sanity-check the runtime: a multi-suite run that returns in ~1s did not re-execute; verify work happened (suite counts, "Test Successful" blocks, forced-run timing) before accepting the exit code.
4. Mirror-image risk: a truncated or grep-filtered failure log reads as green. Never summarize-then-conclude; conclude from the full file plus exit code.

## Input: dune-runtest trap catalog

`dune runtest` exits non-zero on any failure. A filtered check like `dune runtest ... | grep -cE "FAIL|1 failure"` **misses cram failures entirely**: cram prints diff headers (`File "...", line 1, characters 0-0:`), not the word FAIL. A backgrounded gate whose result was never read is UNVERIFIED, not green.

- **difft PATH masking**: this host sets `diff.external=difft` globally. When `dune runtest` renders cram/mdx diffs through `git diff --no-index`, git tries to exec `difft`; if it is not on PATH the whole failure renders as `error: cannot run difft: No such file or directory` / `fatal: external diff died`; the actual pass/fail diff content is lost. `difft` lives at `$HOME/.cargo/bin/difft`; `dune` at `$HOME/.opam/rd/bin/dune`. Gate PATH must include both. Fixing the renderer is not fixing the test: repair PATH, re-run, and only then read the true failure. Do not "fix" tests to satisfy masked output.
- **Cram `%{bin:}` non-expansion**: a cram stanza `(cram (deps %{bin:foo}))` plus a .t line `$ FOO_BIN=%{bin:foo} ./script.sh` does **not** substitute: the literal `%{bin:foo}` reaches bash, which parses the leading `%` as a job spec and fails with `script.sh: line N: fg: no job control`. The deps stanza does place the binary on the test action's PATH, so write `FOO_BIN=foo` (bare name) instead. Verify by `bash -x` on the helper script if unsure.

## Input: workstation gate recipe

Before any dune command the gate environment must resolve the opam-switch bin dir, difft, and the deps lib/pkgconfig/include paths. Gates run in exit-coded redirect form, never pipes; read ALL output. PG-backed suites need their URL env vars pointing at the running container (check `docker ps` first; container start is part of the gate). Out-of-band install-tree checks (dune 3.24 never exposes `_build/install` to sandboxed rules) run from a gate script after `dune build @install`, with the install lib path exported.

## Evidence over confidence

When a claim and a fresh run disagree, report the run: name the proving action, run it after the last edit, read the full output and exit code, classify VERIFIED / PARTIAL / FAILED plainly, and never round a FAILED first run up to "done" after fixing: re-run and report the new result.

## OCaml / ocamlformat specific failure mode

`dune build @fmt` fails (exit 1) on files where ocamlformat prints `ignoring "<file>" (misplaced documentation comments - warning 50)`; the ignore itself is a failure, not a skip. Root cause: a trailing `(** ... *)` doc comment on the line(s) immediately before the next signature item is ambiguous to the compiler (could attach backward or forward). The minimal fix is one blank line after the trailing comment; do NOT relocate comments above their vals, because trailing doc placement is a valid convention and formats clean when unambiguous (verify against a healthy file in the same repo before choosing a fix). Files previously ignored by ocamlformat get their first-ever normalization on the next successful `@fmt --auto-promote` run, so expect a larger diff than the blank lines alone.

Confirm any suspected warning-50 trigger with a minimal probe file run through `ocamlformat --intf` (plus `--enable-outside-detected-project` outside a project root) before editing the real files.

## Git fixup pitfall seen with this flow

`git commit --fixup=<sha>` + `git rebase --autosquash <range>` silently leaves fixup commits stranded if the fixup's target sha is NOT inside the rebased range (the range must include both fixups and their targets, e.g. `HEAD~11` not `HEAD~7` when 4 fixups sit atop 7 targets). Verify after rebasing: `git log --oneline` must show zero `fixup!` subjects.

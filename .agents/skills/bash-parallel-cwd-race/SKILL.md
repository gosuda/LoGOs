---
name: bash-parallel-cwd-race
description: "Bash execution and harness environment quirks playbook: parallel bash cwd race prevention via git -C and absolute paths, harness escaping guards for grep and diff, background job silent failures, prek pre-commit runs in dot-claude avoiding pip lock permission errors, ANSI log outcome counting, strict absence proof verification against false greens, sccache and cargo build directory shadowing workarounds, escape-safe doctrine block propagation via re.sub, Codex agent role TOML file validation, programmatic edit application proofs, and live fix verification against stale logs."
---

Observed in session (2026-09-22): two parallel `bash` calls with different `cwd` (one per git repo, each `git diff`) returned each other's output. The hunk line ranges proved the swap: a diff showing `@@ -199` could not belong to the 135-line file named in its call. Cause: `bash` runs in one persistent shell, so per-call `cwd` is not isolation. Treat the mechanism as inferred; the swapped attribution is measured.

Procedure:

1. Never depend on per-call `cwd` when two `bash` calls run in parallel. Make each command cwd-independent: `git -C <repo> <args>`, absolute paths in `grep`/`stat`/file arguments.
2. Serialize only when the tool itself needs the directory (for example `make` with no `-C`). Otherwise `git -C` twice in one call is enough.
3. When evidence arrives from parallel calls, attribute it by content before trusting the pairing: check that line numbers and paths are possible for the claimed file, as above. Misattributed evidence reads as a passing verification otherwise.
4. `git diff` flag placement, in the same verification flow: `-c name=value` goes before the subcommand, `--no-ext-diff` goes after `diff`:
   `git --no-pager -C <repo> -c diff.external='' diff --no-ext-diff -- <path>`
   Exit 129 with `unknown option: --no-ext-diff` means the flag sat in git's global option slot.
5. `-c diff.external=''` plus `--no-ext-diff` forces unified output when a diff viewer (for example difftastic) is configured as external diff; its decorated output is not machine-parseable.

Verify: for any two-repo evidence batch, each result names a line range that exists in the file it claims, and the per-file change counts match the edits actually made.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://bash-parallel-cwd-race/references/bash-harness-escaping-guards.md` | Use grep -F, --no-ext-diff, and real exit codes when driving bash through this harness: difft masks hunks, grep -c ki... | [skill://bash-parallel-cwd-race/references/bash-harness-escaping-guards.md](references/bash-harness-escaping-guards.md) |
| `skill://bash-parallel-cwd-race/references/bash-harness-quirk-guards.md` | Use when bash cd, backticks, diff.external, or background-job params silently misbehave. | [skill://bash-parallel-cwd-race/references/bash-harness-quirk-guards.md](references/bash-harness-quirk-guards.md) |
| `skill://bash-parallel-cwd-race/references/claude-home-pre-commit-via-prek.md` | Use when running the pre-commit gate in ~/.claude (or a sibling repo) and pre-commit dies with PermissionError on ~/.... | [skill://bash-parallel-cwd-race/references/claude-home-pre-commit-via-prek.md](references/claude-home-pre-commit-via-prek.md) |
| `skill://bash-parallel-cwd-race/references/count-gate-log-outcomes.md` | Count pass/fail from a test-harness log that has ANSI colour and a timing column; also proves a dispatch change with ... | [skill://bash-parallel-cwd-race/references/count-gate-log-outcomes.md](references/count-gate-log-outcomes.md) |
| `skill://bash-parallel-cwd-race/references/no-false-green-absence-proofs.md` | Use before recording any absence-shaped evidence claim (zero matches, empty set, \"not found\", \"no conflict\") from... | [skill://bash-parallel-cwd-race/references/no-false-green-absence-proofs.md](references/no-false-green-absence-proofs.md) |
| `skill://bash-parallel-cwd-race/references/omp-harness-env-quirks.md` | Confirmed omp harness environment quirks: sccache broken, cargo build dir shadowing target dir, cd broken, upstream T... | [skill://bash-parallel-cwd-race/references/omp-harness-env-quirks.md](references/omp-harness-env-quirks.md) |
| `skill://bash-parallel-cwd-race/references/propagate-doctrine-block-without-escape-corruption.md` | Use when propagating a text block between files with re.sub or any escape-interpreting replacement: backslash sequenc... | [skill://bash-parallel-cwd-race/references/propagate-doctrine-block-without-escape-corruption.md](references/propagate-doctrine-block-without-escape-corruption.md) |
| `skill://bash-parallel-cwd-race/references/verify-codex-agent-role-files.md` | Use when adding, renaming, or editing role files in ~/.codex/agents/*.toml, or editing the [agents.*] block in ~/.cod... | [skill://bash-parallel-cwd-race/references/verify-codex-agent-role-files.md](references/verify-codex-agent-role-files.md) |
| `skill://bash-parallel-cwd-race/references/verify-edit-actually-applied.md` | After any programmatic file edit, prove it landed at the intended path in the intended checkout; use when edits go th... | [skill://bash-parallel-cwd-race/references/verify-edit-actually-applied.md](references/verify-edit-actually-applied.md) |
| `skill://bash-parallel-cwd-race/references/verify-fix-live-not-stale-logs.md` | Use when a re-run or restarted process appears to reproduce a bug that was fixed moments ago, showing the same error ... | [skill://bash-parallel-cwd-race/references/verify-fix-live-not-stale-logs.md](references/verify-fix-live-not-stale-logs.md) |

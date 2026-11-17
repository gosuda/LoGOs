---
name: sloplint-selflint-delta
description: "Use when reporting how a sloplint change moved selflint findings: measure like-for-like with one binary across a baseline worktree and HEAD, never against an old JSON snapshot."
---

# Measure the sloplint selflint delta like-for-like

A selflint count is only comparable when the binary, the flags, and the tree are controlled. One baseline in the past was quoted as 298. The real figure was 326. A stored snapshot (`.outline/audit/final-self-lint.json`, 175 findings) was also wrong to use. Both errors came from comparing different binaries, flags, or tree snapshots.

## Procedure

1. Check out the baseline tree in a worktree (for example `.outline/worktree/<name>`) at the baseline commit. Confirm `git status --porcelain` is empty there.
2. Build the HEAD binary once: `cargo build --release -p sloplint`.
3. Run the same binary in both trees, always with `--no-cache` so a warm cache cannot hide or replay findings:
   ```bash
   B=<repo>/target/release/sloplint
   env -C <baseline-worktree> $B . --no-cache --format json > /tmp/sl-base.json
   env -C <repo> $B . --no-cache --format json > /tmp/sl-now.json
   ```
4. Diff with a Counter keyed by `(path, rule)`, not by line, so moved code does not show as add plus remove. Map renamed paths first (for example `typescript_imports.rs` to `typescript/imports.rs`).
5. To show whether the linter's own behavior changed, run the OLD binary and the NEW binary on the SAME baseline tree. Equal output proves only that this repo's code does not reach the changed rule paths. It does not prove the behavior is unchanged. Cite the rule-level tests for that.
6. Report baseline count, head count, net change, and the full per-file add and remove lists. Write the command into the report. Remove the `/tmp` scratch files with `rip -f`.

## Traps

- `cd` is unreliable on this host. Use `env -C` for every run.
- Never write "mostly from X" without the per-rule list behind it.
- New warnings in files you touched are defects in your change. Fix them, or decline each one with a reason. Do not hide them behind `deny=0`.

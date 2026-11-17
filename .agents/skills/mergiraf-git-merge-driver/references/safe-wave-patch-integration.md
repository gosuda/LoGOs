---
name: safe-wave-patch-integration
description: "Use when integrating multi-worker edits from one git checkout into atomic commits, or when git diff output looks like difft and git apply fails with 'No valid patches'."
---

# Safe wave patch integration

Use when parallel workers edited disjoint files in one checkout and you must land one concern per commit, or when a saved patch will not apply.

## Why patches corrupt

- If `diff.external` is set (for example to `difft`), plain `git diff > file.patch` writes the external tool's display format, not a unified diff. `git apply` then fails with `No valid patches in input`.
- The fix is a subcommand flag: `git diff --no-ext-diff`. `git --no-ext-diff diff` (flag before the subcommand) is invalid and errors as unknown option, producing empty files.

## Procedure

1. Never reset or checkout the tree before the work is recoverable twice:
   - `git stash push -m <wave>-backup --keep-index` (objects survive any later reset), then
   - export per-concern patches with `git diff --no-ext-diff --binary <base> <stash> -- <paths>`.
2. Run `git apply --check` on every patch against the clean base. Only then clear the tree.
3. Apply one patch, run that concern's focused proof, commit, repeat. Keep the stash until every concern is committed.
4. Note: unstaged-diff patches use `i/` and `w/` prefixes instead of `a/` and `b/`; `git apply` accepts both. A byte-compare of two patch files will differ on prefixes alone, so normalize prefixes before calling two patches different.

## Traps seen in practice

- A first wave's edits were lost by exporting difft output and running `git checkout -- .` before checking `git apply`. Recovery cost was a full re-dispatch. The stash-first rule prevents this.
- Background cargo runs keep compiling the tree as it changes; a proof started before other patches are applied can fail on code that is not part of its concern. Serialize proofs per concern on a clean single-concern tree.
- Filtered cargo output lies twice: multiple test-name filters must go after `--` (`cargo test -p x --lib -- name1 name2`), and `| grep ... | tail` reports grep's exit code. Use `set -o pipefail` or redirect to a log and echo the real exit code. A `0 passed` result means the filter matched nothing (check `#[cfg]` feature gates on test modules), never count it as proof.

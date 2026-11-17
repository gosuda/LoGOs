---
name: precommit-hook-check-staged-index
description: "Use when a pre-commit format hook fails on files not in the commit, or a shared dirty tree has unstaged work beside staged files."
---

# Pre-commit format hooks must check the staged index, not the working tree

## Symptom

- `git commit` fails in the hook with rustfmt or gofmt diffs for files that are **not staged**.
- Typical cause: the hook runs `rustfmt --check <staged paths>` on working-tree files. rustfmt follows `mod` declarations, so staging `lib.rs` or a `mod.rs` pulls in every unstaged child module, including files other workers are still writing.
- Second defect of the same hook: the working-tree file can differ from the staged blob, so the hook checks content that is not what gets committed.

## Fix: export the index and check there

Recipe (just, bash shebang form):

```just
staged-format:
    #!/usr/bin/env bash
    set -euo pipefail
    index="$(mktemp -d)"
    trap 'rip -f "$index"' EXIT
    git checkout-index --all --prefix="$index/"
    cd "$index"
    mapfile -t go_files < <(git -C "{{justfile_directory()}}" diff --cached --name-only --diff-filter=ACMR -- '*.go')
    mapfile -t rs_files < <(git -C "{{justfile_directory()}}" diff --cached --name-only --diff-filter=ACMR -- '*.rs')
    test "${#go_files[@]}" -eq 0 || test -z "$(gofmt -l "${go_files[@]}")"
    test "${#rs_files[@]}" -eq 0 || rustfmt --check --edition 2024 "${rs_files[@]}"
```

`git checkout-index --all --prefix=DIR/` writes the staged content, so module recursion stays inside what the commit holds.

## Rules

1. Never bypass the hook with `--no-verify`. Repair the hook, then commit with it running. If a commit already went in without the hook: `git reset --soft HEAD~1`, fix the hook, recommit.
2. Prove the repaired hook still rejects bad input: stage one unformatted file, run the recipe, expect non-zero, then unstage and remove the probe file.
3. To verify a partial commit builds (some `mod` lines staged, others not), run the build and lints in the same kind of index export (`git checkout-index -a --prefix=/tmp/x/`), not in the dirty tree.
4. To stage a parent-owned file with only some of its working-tree lines, write the wanted blob and set it in the index without touching the working file:
   `blob=$(git show HEAD:path | <transform> | git hash-object -w --stdin); git update-index --cacheinfo 100644,$blob,path`

## Related trap: `just recipe NAME=value`

`just go-check PKG=./x/...` does **not** set a parameter by name; the recipe receives the literal text `PKG=./x/...`. Confirm with `just --dry-run`. Either call positionally, or strip the prefix in the recipe: `{{ trim_start_match(PKG, 'PKG=') }}`. For several optional named arguments, take `*ARGS` and parse `NAME=value` tokens in a bash `case`.

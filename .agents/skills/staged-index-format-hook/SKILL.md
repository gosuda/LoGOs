---
name: staged-index-format-hook
description: "Use when a pre-commit format hook fails on files outside the commit, or parallel workers leave unstaged in-flux files in a shared tree."
---

# Check the staged index, not the working tree, in a format hook

## Symptom
- `git commit` fails in the pre-commit hook with `rustfmt --check` diffs in files that are not staged.
- Cause: `rustfmt` follows `mod` declarations from a staged file into working-tree files that other workers are still editing. `gofmt -l <staged paths>` has the same flaw in a weaker form: it reads the working-tree copy, which can differ from the staged blob.

## Fix
Export the index to a temporary directory and run the formatters there, on the staged paths only.

```bash
#!/usr/bin/env bash
set -euo pipefail
index="$(mktemp -d)"
trap 'rip -f "$index"' EXIT            # or rm -rf where rip is absent
git checkout-index --all --prefix="$index/"
repo="$(git rev-parse --show-toplevel)"
cd "$index"
mapfile -t go_files < <(git -C "$repo" diff --cached --name-only --diff-filter=ACMR -- '*.go')
mapfile -t rs_files < <(git -C "$repo" diff --cached --name-only --diff-filter=ACMR -- '*.rs')
test "${#go_files[@]}" -eq 0 || test -z "$(gofmt -l "${go_files[@]}")"
test "${#rs_files[@]}" -eq 0 || rustfmt --check --edition 2024 "${rs_files[@]}"
```

In a Justfile, write it as a shebang recipe and use `{{justfile_directory()}}` for `$repo`.

## Rules
- Never pass `--no-verify` to get past the false failure. Fix the hook, then commit with the hook running.
- To commit a tracked file with only part of its working-tree change (for example one `mod` line of a parent-owned `lib.rs`), build the blob and stage it directly:
  `blob=$(git show HEAD:path | <transform> | git hash-object -w --stdin); git update-index --cacheinfo 100644,$blob,path`
- To verify that the staged tree builds while the working tree is in flux, run the build in the same kind of export (`git checkout-index -a --prefix=/tmp/x/`), with `CARGO_TARGET_DIR` or `GOCACHE` under `/tmp`.

## Negative control
Stage an unformatted file, run the hook recipe, expect a non-zero exit, then unstage and remove the file.

## Related trap: `just recipe NAME=value`
`just go-check PKG=./x/...` passes the literal text `PKG=./x/...` as the positional value; only `just NAME=value recipe` is an override. If documented commands use the trailing form, strip the prefix inside the recipe: `{{ trim_start_match(PKG, 'PKG=') }}`. Check with `just --dry-run`.

---
name: byte-exact-fixtures-under-autocrlf
description: "Use when committing hash-pinned fixtures, goldens, or corpora and git warns \"CRLF will be replaced by LF\"."
---

# Byte-exact fixtures under core.autocrlf

## Symptom

`git add` prints `warning: in the working copy of '<file>', CRLF will be replaced by LF the next time Git touches it`. The repository holds files whose bytes are pinned by a hash (corpus manifest, golden output, `SOURCES.json`).

## Cause

`git config core.autocrlf` is `input` (or `true`). Git stores the blob with LF. The working file keeps CRLF, so local hash checks pass. A fresh checkout gets LF and fails the hash check.

## Fix

1. Confirm the mismatch: compare `git show "HEAD:<file>" | sha256sum` with `sha256sum <file>`.
2. Turn off conversion in the repository, not in user config: write `.gitattributes` with `* -text` (or a narrower glob such as `corpus/** -text`). Commit it alone.
3. Re-stage the affected files: `git add --renormalize <dir>`. Commit.
4. Prove the committed bytes, not the working tree: `git archive HEAD <dir> | tar -x -C <scratch>` and run the hash check inside the scratch directory.

## Rules

- A hash check on the working tree does not prove the committed bytes. Always check an archive or a clean checkout.
- Add the attribute before the first commit of byte-pinned files when you can.
- Remove the scratch directory with `rip -f`.

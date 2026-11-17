---
name: byte-exact-fixtures-in-git
description: "Use when committing fixtures, goldens, or corpora whose bytes are hashed or compared, and git warns that CRLF will be replaced by LF."
---

# Byte-exact fixtures in git

## Symptom

`git add` prints `CRLF will be replaced by LF the next time Git touches it`, or a hash manifest that passes on disk fails on a fresh checkout. Cause: `core.autocrlf` (often `input`, set globally) normalises line endings in the committed blob, so the blob differs from the working file.

## Detect

Compare the blob with the file for one affected path:

```
git config core.autocrlf
git show "HEAD:<path>" | sha256sum
sha256sum "<path>"
```

Different hashes mean the commit holds converted bytes.

## Fix

1. Turn conversion off with a tracked attribute, not a local config change. For a project that compares bytes everywhere, write `.gitattributes` with `* -text`. For a narrower scope, use `<dir>/** -text`.
2. Commit `.gitattributes` first.
3. Run `git add --renormalize <dir>` and commit the restored blobs as a second commit.

## Verify from the commit, not the working tree

The working tree always matches itself. Check the committed bytes:

```
mkdir /tmp/verify && git archive HEAD <dir> | tar -x -C /tmp/verify
(cd /tmp/verify && <hash check, for example sha256sum -c over the manifest rows>)
```

Remove the scratch directory afterwards.

## Notes

- Run the detect step before the first commit of any fixture set that includes files from Windows-origin sources.
- A manifest check that reads the working tree does not catch this defect; only a check on `git archive` or a fresh clone does.

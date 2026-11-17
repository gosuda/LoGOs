---
name: byte-exact-fixtures-git-eol-guard
description: "Use when committing fixtures, goldens, or a corpus whose bytes are pinned by hashes or byte-compare gates."
---

# Byte-exact fixtures: guard against Git line-ending conversion

## When this applies

A repository commits files whose exact bytes matter: a harvested test corpus with a hash manifest, golden outputs compared with `cmp`, generated tables checked by a `-check` run, or fixtures that deliberately hold CRLF or lone CR.

## The trap

With `core.autocrlf=input` (or `true`), `git add` converts CRLF to LF in the stored blob. The working tree still holds the original bytes, so every local check passes. A fresh checkout gets the LF blob, and the manifest hash or byte comparison fails there.

The only signal at commit time is this warning, which is easy to miss in a long `git add`:

```
warning: in the working copy of '<path>', CRLF will be replaced by LF the next time Git touches it
```

## Procedure

1. Before the first commit of such files, check the setting: `git config core.autocrlf`.
2. Add a `.gitattributes` that turns conversion off. For a project whose outputs are all byte-deterministic, use the whole tree:

   ```
   * -text
   ```

   For a mixed project, scope it: `corpus/** -text`, `spec/golden/** -text`.
3. Commit `.gitattributes` first, as its own commit.
4. If fixtures were already committed, restore their bytes: `git add --renormalize <dir>` and commit. `git status --short` shows which files changed.
5. Prove the committed bytes, not the working tree. Check the archive of `HEAD`:

   ```sh
   mkdir /tmp/verify && git archive HEAD <dir> | tar -x -C /tmp/verify
   (cd /tmp/verify && <hash check over the manifest>)   # for example: sha256sum -c --quiet
   ```

   A spot check for one file: compare `git show HEAD:<path> | sha256sum` with `sha256sum <path>`.
6. Remove the scratch directory.

## Checks that do not prove it

- A hash check over the working tree: it reads the unconverted files.
- `git status` being clean: Git treats the converted blob as equal to the working file.

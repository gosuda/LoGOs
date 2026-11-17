---
name: verify-committed-bytes-of-hashed-fixtures
description: "Use when committing fixtures, goldens, or generated files whose SHA-256 a manifest records, or when proving a generator is idempotent."
---

# Verify committed bytes of hashed fixtures

A manifest hash describes the bytes on disk. Git may store other bytes, and a path listing is not a content check. Both faults pass a casual check and fail on a fresh checkout.

## Line-ending conversion

1. Read `git config core.autocrlf` before the first commit of fixtures. A value of `input` or `true` rewrites CRLF to LF in the blob. The warning `CRLF will be replaced by LF the next time Git touches it` at `git add` time is the symptom.
2. Turn conversion off before the fixtures are committed. For a repository whose outputs must be byte-exact, commit `.gitattributes` with `* -text`. Use a narrower pattern (`corpus/** -text`) only when other paths need conversion.
3. If fixtures were already committed, run `git add --renormalize <dir>` after the attribute is in place, and commit the restored blobs as their own commit.

## Prove the committed bytes, not the working tree

Check the manifest against what Git stores:

```sh
mkdir /tmp/verify && git archive HEAD <dir> | tar -x -C /tmp/verify
(cd /tmp/verify && <print "sha256  path" rows from the manifest> | sha256sum -c --quiet) && echo archive-manifest-ok
rip -f /tmp/verify
```

A check that reads the working tree passes even when every blob is wrong.

## Prove a generator is idempotent

`git status --porcelain` lists paths and status flags. Its hash stays equal when file contents change, so it proves nothing about stability. Hash the contents:

```sh
h() { find <generated dirs and files> -type f -print0 | sort -z | xargs -0 sha256sum | sha256sum; }
a=$(h); <generator>; b=$(h); <generator>; c=$(h); echo "$a"; echo "$b"; echo "$c"
```

The three digests must be equal. Count the hashed files and compare the count with the number the generator says it wrote, so that no output directory is missed.

Repeat the comparison after any refactor of the generator.

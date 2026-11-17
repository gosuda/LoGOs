---
name: write-tool-follows-symlinks
description: "Use when replacing a symlink with a real file or wrapper: the write tool follows symlinks and overwrites the target, so rm the symlink first or the target is corrupted and self-recursive references may result."
---

The `write` tool resolves symlinks: writing to `~/.local/bin/foo` when it is `foo -> /opt/dist/bin/foo` overwrites `/opt/dist/bin/foo`, not the link. If the new content references the dist path (e.g. `REAL=/opt/dist/bin/foo`), the script execs itself and hangs.

Before writing a wrapper or replacement over a path that was ever a symlink:

```bash
readlink <path>          # if it prints a target, it is a symlink
rm -f <path>             # remove the link FIRST
# then write the new file, or use a different name entirely
```

If the damage already happened, restore the target from another copy of the same release (byte-identical copies often exist: package caches, sibling installs, the release tarball) or re-fetch the file from upstream and verify with md5/sha.

Cheap habit: `file <path>` or `ls -l` before any `write` onto `~/.local/bin`, `~/.cargo/bin`, or other link-heavy dirs.

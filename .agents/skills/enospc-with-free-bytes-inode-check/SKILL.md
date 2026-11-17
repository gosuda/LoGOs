---
name: enospc-with-free-bytes-inode-check
description: "Use when builds, commits, or mktemp fail with \"No space left on device\" while df -h shows free space, especially with many subagents using /tmp caches."
---

# ENOSPC with free bytes: check inodes

## Symptom

- `No space left on device` from `mktemp`, `git checkout-index`, `cargo`, `go build`, or `lake build`.
- `df -h /tmp` shows many GiB free.

## Diagnosis

1. Run `df -i /tmp`. `IUse% 100%` means the tmpfs is out of inodes, not bytes.
2. Count entries per suspect directory: `find <dir> -xdev | wc -l`. Do not use `du`; it reports bytes.
3. Check the `rip` graveyard (`/tmp/graveyard-$USER`). `rip -f` moves files there, so buried build caches keep their inodes.

## Fix

1. Delete buried regenerable caches from the graveyard with plain `rm -rf` (Go build caches, cargo target and build dirs, `.lake` dirs, scratch workspace copies). Leave anything that is not regenerable.
2. Re-run `df -i /tmp` and confirm free inodes.
3. Tell every running subagent to retry, and to remove its own build caches under `/tmp` with `rm -rf <exact path>`, not `rip -f`.

## Prevention

- Worker contract: one cache dir per worker under `/tmp`, removed with `rm -rf` at the end. Keep `rip -f` for non-regenerable paths only.
- For cargo set both `CARGO_TARGET_DIR` and `CARGO_BUILD_BUILD_DIR`; a global build dir otherwise overrides the per-worker target dir.
- Hooks that export the git index to a temp dir must export only the files they check (`git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix=...`) and delete the copy with `rm -rf`. A full-index export of a large corpus on every commit burns thousands of inodes.
- `df` can hang on a loaded host; give it a timeout and do not combine it with other checks in one command.

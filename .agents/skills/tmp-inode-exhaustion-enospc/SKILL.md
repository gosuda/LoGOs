---
name: tmp-inode-exhaustion-enospc
description: "Use when builds, commits, or mktemp fail with ENOSPC (\"No space left on device\") under /tmp while df -h shows free space, or when orchestrated workers bury build caches with rip."
---

# ENOSPC on /tmp with free bytes: inode exhaustion

## Symptom
- `mktemp`, `cargo`, `go build`, `lake build`, or a git hook fails with `No space left on device`.
- `df -h /tmp` shows many GiB free.

## Diagnose
1. Run `df -i /tmp`. `IUse% 100` confirms inode exhaustion (tmpfs has a fixed inode count).
2. Count inodes per candidate: `find <dir> -xdev | wc -l`. Check the `rip` graveyard first: `/tmp/graveyard-$USER`.

## Cause seen in practice
- `rip -f` moves paths into a graveyard under `/tmp`. Buried build caches (Go `GOCACHE`, cargo target and build dirs, `.lake`, exported trees) keep all their inodes.
- A pre-commit hook that exports the whole index into `mktemp -d` on every commit and buries the copy with `rip` adds thousands of inodes per commit.

## Fix
1. Free inodes: delete only regenerable entries inside the graveyard with plain `rm -rf` (build caches, scratch exports from this session). Leave entries of unknown origin and everything under the graveyard's `home/` subtree.
2. Recheck with `df -i /tmp`.
3. Change the rule for workers: remove their OWN build caches and scratch build trees under `/tmp` with `rm -rf <exact path>`; keep `rip -f` for everything else.
4. Make hooks export only the files they check (`git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix="$dir/"`) and delete the copy with `rm -rf` in an EXIT trap.
5. Tell running workers to retry the failed command; give each worker one cache dir (`GOCACHE`, `CARGO_TARGET_DIR`, `CARGO_BUILD_BUILD_DIR`) under `/tmp` and have it remove them at the end.

## Related trap: racing your own export
- Tool calls sent in one parallel batch run concurrently. An "export tree" call and a "run gate in that tree" call in the same batch race: the gate sees missing files (`failed to resolve mod`, `Could not locate working directory`, phantom format diffs).
- Put export and gate in ONE command, or in separate turns.

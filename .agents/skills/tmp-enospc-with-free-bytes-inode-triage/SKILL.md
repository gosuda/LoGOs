---
name: tmp-enospc-with-free-bytes-inode-triage
description: "Use when builds, commits, or mktemp fail with ENOSPC under /tmp while df -h shows free space, especially during multi-agent campaigns that remove build caches with rip."
---

# ENOSPC under /tmp with free bytes: inode triage

## Symptom

- `No space left on device` from `mktemp`, `git checkout-index`, `cargo`, `go build`, or `lake build` under `/tmp`.
- `df -h /tmp` shows many free gigabytes.

## Cause to check first

`/tmp` is a tmpfs with a fixed inode count. Run `df -i /tmp`. `IUse% 100` means inodes are gone, not bytes.

`rip -f` moves files into a graveyard under `/tmp` (`/tmp/graveyard-$USER`). A buried build cache keeps every inode. A campaign whose workers bury Go caches, cargo target directories, `.lake` directories, and scratch exports fills the inode table quickly.

## Fix

1. Confirm: `df -i /tmp | tail -n 1`.
2. List the graveyard: `ls /tmp/graveyard-$USER/tmp`. It mirrors the original absolute paths.
3. Delete only buried entries that are regenerable build artifacts of the current job (cache, target, build, scratch export directories) with plain `rm -rf -- <exact graveyard path>`. Leave unknown entries and everything under the graveyard's `home/` subtree.
4. Re-run `df -i /tmp` and retry the failed command.

`du -sh` and `df` on a loaded host can take minutes. Give them a long timeout or run them in the background.

## Prevention in multi-agent work

- Tell every worker: remove your own build caches and scratch build trees under `/tmp` with plain `rm -rf <exact path>`, because they are regenerable. Keep `rip -f` for anything that is not regenerable.
- Give each worker one cache directory and require its removal at the end. For cargo set both `CARGO_TARGET_DIR` and `CARGO_BUILD_BUILD_DIR`; a global build directory overrides the target directory.
- A pre-commit hook that exports the index to a temporary directory must export only the files it checks (`git ls-files -z -- '*.go' '*.rs' | git checkout-index -z --stdin --prefix=...`) and delete the export with `rm -rf`, not `rip`.

## Related trap: export and gate in one parallel tool batch

Tool calls in one batch can run at the same time. A call that rebuilds a scratch export (`rm -rf` then `git archive | tar -x`) and a second call that runs a gate in that directory will race. The gate then reports missing files or a missing working directory, and the result is noise. Put the export and the gate in one command, or in separate turns.

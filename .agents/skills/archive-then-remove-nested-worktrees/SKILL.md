---
name: archive-then-remove-nested-worktrees
description: "Use before bulk-deleting git worktrees or scratch checkouts that may nest other worktrees, clones, reference corpora, or ignored user data."
---

# Archive, then remove nested worktrees

Bulk removal of old checkouts loses data in ways a ref-only archive misses. Every gap below was hit in practice. Each one must be closed and checked before the first `rm`.

## Gaps to close, in order

1. **Each checkout's commit.** Create `refs/archive/worktree/<name>` at its `HEAD`. If the object is not in the main repo, use `git fetch <wt> +<head>:<ref>`. Read the ref back.
2. **Tracked changes.** Save `git diff HEAD --binary` to `<name>.patch`. The gate checks that the patch equals a fresh `git diff HEAD` byte for byte.
3. **Untracked files.** Pipe `git ls-files -o --exclude-standard -z` into `tar --null -czf <out> -C <wt> -T -`. Put `-C` before `-T -`, or tar looks for the paths in the wrong directory.
4. **Ignored files (`ls-files -o -i --exclude-standard`).** These hold user data: fuzz corpora, crash artifacts, `tasks/`, `tmp/`, `.outline/` stage files.
   - Do not cap file size. A `-size -64M` filter silently dropped files.
   - Do not use `--ignore-failed-read`.
   - Checking that a tar can be listed is not enough. Require its entry count (excluding lines ending in `/`) to equal the selected file list.
5. **Directories skipped by name.** Audit them; do not assume they are caches. Treat a directory as rebuildable only if it has `CACHEDIR.TAG` or `.rustc_info.json`, or is a known tool cache (`__pycache__`, `.ruff_cache`, `.pytest_cache`). Archive every other skipped directory in full.
6. **Reference copies (`.references/`, corpus dirs).** Compare by content hash, not path and size. Archive each file whose hash main lacks. In practice, 27 of 27 `.references/` copies differed from main by 603 to 1,326 files each.
7. **Nested git repositories.** Run `find <root> -mindepth 2 -name .git -type d -prune`. An object existing in main (`git cat-file -e`) does not protect it, because `git gc` can prune it. Pin every branch tip and `HEAD` with a ref in the matching repo (`refs/archive/nested/<name>/<n>`) and read the ref back. A repo with any commit not present there gets `git bundle create --all` followed by `git bundle verify`.

## Removal gate

The removal script checks everything again, writes a per-step `verified` marker, and refuses on any gap. It deletes only when run with `--remove`. Run it check-only first.

- Use `git worktree remove --force --force` for registered worktrees.
- Use `rm -rf -- "${repo:?}/…/${w##*/}"` for everything else.
- Make nested read-only directories writable (`chmod u+w` on directories only) before a retry.

## Pitfalls

- **Parallel `xxhsum -P N` into one pipe interleaves lines.** Give each worker its own part file (`sh -c 'xxhsum -H128 "$@" > "$0/$$.part"'`). Validate a 32-character hash on every line, and check that the hash-line count equals the file count.
- **`set -o pipefail` with `grep -q` downstream** gives false misses when the producer dies of SIGPIPE. Count with `wc -l` instead.
- **`du` on ZFS with compression** shows `1.0K` for real archives. Check archive size with `stat -c %s` and an extraction plus `cmp`.
- **`rip` keeps its graveyard under `/tmp`**, a tmpfs that cannot hold terabytes. For bulk data, archive first and then `rm`.
- **A review objection that names a gap means stop the removal job first**, then inspect it. Check what was already deleted: `.git` is missing in a partly removed checkout, and the `git status` deleted count shows how far it got.

---
name: archive-then-remove-worktree-farm
description: "Use before bulk-deleting many git worktrees or scratch checkouts (TB scale) that may hold unique commits, uncommitted or ignored data, nested repos, or reference-corpus copies."
---

# Archive, then remove a worktree farm

Bulk deletion of agent worktrees loses data in classes a ref-only archive misses. Run every gate below, write a `verified` marker per gate, and make the removal script refuse unless every marker exists. Run the removal check-only first; delete only with an explicit `--remove` flag.

## Gates (all required)

1. **Commits:** `git update-ref refs/archive/worktree/<name> <HEAD>` per checkout (fetch the object first if the main repo lacks it). Removal check: ref equals current HEAD.
2. **Tracked changes:** `git -C <w> diff HEAD --binary > <name>.patch`. Removal check: `cmp` against a fresh diff.
3. **Untracked files:** `git ls-files -o --exclude-standard -z | tar --null -czf out.tgz -C <w> -T -`. `-C` must come BEFORE `-T`, or tar resolves paths from the wrong directory.
4. **Ignored files:** `git ls-files -o -i --exclude-standard --directory` lists user data too: fuzz corpora and crashes, `tasks/`, `tmp/`, `.outline/` stage files. Archive them. No size cutoff. Read failures must abort (never `--ignore-failed-read`). Count check: `tar -tf | grep -vc '/$'` equals the file-list line count.
5. **Excluded-by-name directories:** audit every directory you skip. Skip only those with a `CACHEDIR.TAG` or `.rustc_info.json` marker, plus `__pycache__`, `.ruff_cache`, `.pytest_cache`. Archive any directory without a marker (nested `kani-*`, `.lake`, `.sloplint`) in full.
6. **Duplicate copies (corpus, `.references/`):** never assume a copy equals the main one. Hash both trees with `xxhsum -H128` and archive the files whose content main lacks. A path-and-size match is not enough: 27 of 27 `.references/` copies differed in content. In parallel hashing, each `xargs -P` worker must write its own part file, because a shared pipe interleaves lines. Reject any line whose hash is not 32 hex digits, and check the hash-line count equals the file count.
7. **Nested repositories:** every archive pass skips `.git`. For each nested `.git`, gather branch tips plus HEAD. If the counterpart repo has them, pin them with refs there (`refs/archive/nested/<name>/<n>`) and read each back. Object existence (`cat-file -e`) is not enough, because `git gc` can prune unreferenced commits. Otherwise `git bundle create --all` plus `git bundle verify`.
8. **Read-only files:** corpus copies hold mode-444 files in read-only directories. Fix directory write bits (`find -type d ! -perm -u+w -exec chmod u+w`) before removal, or `rm` aborts partway.

## Removal

- Use `git worktree remove --force --force` for registered worktrees and a guarded `rm -rf -- "${repo:?}/.outline/worktree/${name}"` for the rest; then run `git worktree prune`.
- Never start removal before every gate passes. A removal that aborts partway leaves partial copies that no later content check can prove.
- On ZFS, free space returns slowly. Watch `zpool get freeing <pool>`; also check `usedbysnapshots`.

## Pitfalls seen

- A `grep -q` on a pipe with `set -o pipefail` gets SIGPIPE on the writer and reports false misses. Count with `wc -l` instead.
- `du` sizes on compressed filesystems understate archives; check with `stat -c %s` and an extract-and-`cmp` probe.
- `/tmp` may be tmpfs: keep archives on the same disk as the repo, never in `/tmp`.

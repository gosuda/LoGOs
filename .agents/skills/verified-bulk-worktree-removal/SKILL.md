---
name: verified-bulk-worktree-removal
description: "Use before deleting many old git worktrees or scratch checkouts with rm/git worktree remove: lists every data class that a ref-only archive misses and the verify gate that must pass first."
---

# Verified bulk worktree removal

A ref per worktree is not an archive. Every class below was missed at least once in a real 142-worktree, 10 TB cleanup. Each miss was caught only by review. Cover all of them, and gate the deletion on a script that checks each one.

## Data classes to archive

1. **HEAD commit.** Create `refs/archive/worktree/<name>` in the main repo, using `git fetch <wt> +HEAD:ref` when main lacks the object. A gate must later check that the ref equals the worktree's current HEAD.
2. **Tracked changes.** Save `git -C wt diff HEAD --binary > name.patch`. The gate re-diffs and compares with `cmp`.
3. **Untracked files.** Use `ls-files -o --exclude-standard -z | tar --null -czf out -C wt -T -`. Put `-C` before `-T`, because tar options are positional.
4. **Ignored files.** These hold user data: fuzz corpora and artifacts, `tasks/`, `tmp/`, stage files under `.outline/`. Use `ls-files -o -i --exclude-standard --directory`. Do not use a size cutoff. Read failures must abort. Exclude only directories that carry a rebuild marker (`CACHEDIR.TAG`, `.rustc_info.json`) or are known tool caches (`__pycache__`, `.ruff_cache`, `.pytest_cache`).
5. **Excluded directories without a marker.** Audit every pruned directory name. Directories named `kani-*`, `.lake`, `.sloplint`, and nested worktree copies had no marker. Archive them in full.
6. **Reference or corpus copies assumed to be duplicates of main.** Compare them by content hash, never by path and size. Every one of 27 `.references/` copies differed from main. Archive each file whose content main lacks.
7. **Nested git repositories (`.git` dirs inside worktrees).** Any archive that skips `.git` misses them. For each nested repo, collect the commits its refs and HEAD point to. If main's counterpart has those objects, **create pinning refs** (`refs/archive/nested/<repo>/<n>`) and read them back; existing objects alone can be pruned by gc. Otherwise use `git bundle create --all` and then `git bundle verify`.
8. **Directories where `git ls-files` fails** (for example "directory entry not superset of prefix"). Archive every file except rebuild-marked output.

## Verification rules

- Every tar must hold exactly as many entries as its file list: `tar -tf | grep -vc '/$'` equals `wc -l` of the list. `du` on ZFS shows compressed size, so a tiny `du` value is not proof the tar is empty. Check with `stat` and the entry count.
- Parallel hashing must write one part file per worker (`xargs -P` with `sh -c '... > "$dir/$$.part"'`). Output from 48 processes in one pipe interleaves lines and creates false paths. Reject any line without a hash of the expected length, and check that the hash count equals the file count.
- Each archive step writes a `verified` marker file only after it fully succeeds. The removal script refuses unless every marker exists. It runs in check-only mode by default and deletes only with `--remove`.

## Removal

- Read-only directories inside corpora make `rm` fail partway through. Fix permissions only after every archive check passes. A partial removal is not recoverable for content that was never hashed.
- Use `git worktree remove --force --force` for registered worktrees. Use a guarded `rm -rf -- "${repo:?}/.outline/worktree/${w##*/}"` for the rest. Then run `git worktree prune`.
- Run every archive step before any deletion attempt. When a review raises a new data class, stop the running removal immediately and check how far it got (worktree count, registered count, any worktree with a missing `.git`).

## Disk

Copy large datadirs with `cp -a --reflink=always` on ZFS when block cloning is enabled (`/sys/module/zfs/parameters/zfs_bclone_enabled` = 1). The copy uses no extra space at first.

---
name: archive-then-remove-git-worktrees
description: "Use when bulk-deleting many old git worktrees or scratch checkouts that may hold unique commits, uncommitted changes, ignored user data, or nested repos."
---

# Archive, then remove git worktrees

Bulk deletion of old checkouts loses data unless every class of content is archived and verified first. Each class below was missed once in practice. Do not delete until every row has a verified archive.

## Content classes and their archive

| Class | How to find | Archive | Verify |
|---|---|---|---|
| Commits on no branch | `git -C $w rev-parse HEAD` | `refs/archive/worktree/<name>` in the main repo (`git fetch $w +$head:ref` if the object is missing) | ref equals current HEAD |
| Tracked changes | `git -C $w diff HEAD --binary` | `<name>.patch` | `cmp` against a fresh diff |
| Untracked files | `git ls-files -o --exclude-standard -z` | tar | tar lists |
| Ignored user data (fuzz corpora, `tmp/`, `tasks/`, `.outline/` stage files) | `git ls-files -o -i --exclude-standard --directory` | tar of every file, **no size cutoff** | tar entry count equals file-list line count |
| Nested worktree copies inside checkouts | include them in the ignored pass | same tar | same count |
| Corpus or reference copies (`.outline/reference-corpus`, `.references/`) | find the directories | content-hash every file (xxh128) against the main copy; archive files whose hash main lacks | count of hash lines equals file count |
| Nested git repos (`.git` dirs below depth 1) | `find -mindepth 2 -name .git -type d -prune` | if main's matching repo lacks any ref/HEAD commit: `git bundle create --all` | `git bundle verify` |
| Excluded "cache" dirs | audit every pruned dir name | archive any dir without `CACHEDIR.TAG` / `.rustc_info.json`, or not a known tool cache | count check |

## Pitfalls observed

- Size and path comparison is not content comparison: same-size files can differ. Hash contents.
- `.references/` copies looked like duplicates; all 27 differed by 600–1,326 files.
- Parallel `xargs -P` writers into one pipe interleave lines and corrupt hash output. Have each worker write its own part file, and validate the hash length per line.
- `tar ... -T - -C dir` puts `-C` after the list, so it has no effect. Use `tar -C "$w" -T list`.
- `--ignore-failed-read` hides lost files. Never use it on an archive that gates a deletion.
- `du` on compressed filesystems (ZFS) under-reports; check with `stat -c %s` and `tar -tf | wc -l`.
- `git ls-files` can fail ("directory entry not superset of prefix") in broken checkouts. Fall back to a full `find` of the directory minus marked build output.
- Read-only files in corpus copies make `rm -rf` fail partway, leaving a partly deleted checkout. Audit the archive before any removal attempt, since a partial run cannot be undone.
- `rip` keeps its graveyard on `/tmp` (tmpfs); it cannot hold terabytes. Plain removal is only safe after full archive verification.

## Removal gate

One script, check-only by default, `--remove` to delete:
1. For every checkout: ref, patch, untracked, and ignored checks above.
2. Require marker files written only by passing hash, extra-dir, and nested-repo runs.
3. Refuse on any gap; print each gap.
4. On `--remove`: `git worktree remove --force --force` for registered worktrees, guarded `rm -rf -- "${repo:?}/.outline/worktree/${name}"` otherwise, then `git worktree prune`.

Get explicit user approval of the listing before step 4.

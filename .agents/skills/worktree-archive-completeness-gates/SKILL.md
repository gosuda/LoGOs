---
name: worktree-archive-completeness-gates
description: "Use before deleting many git worktrees or scratch checkouts: the data classes an archive misses and the checks that prove it complete."
---

# Worktree archive completeness gates

Use this before any bulk `git worktree remove` or `rm -rf` of checkouts. Each item below was a real near-loss. A removal script runs only after every gate writes a verified marker; the script refuses on any missing marker and deletes only with an explicit `--remove` flag.

## Data classes and how to keep each

| Class | Keep it by | Trap |
|---|---|---|
| Checked-out commit | `git update-ref refs/archive/worktree/<name> <HEAD>` in the main repo (fetch the object first if absent) | none |
| Tracked changes | `git diff HEAD --binary > <name>.patch`; at gate time compare byte-equal with `cmp` | none |
| Untracked files | `git ls-files -o --exclude-standard -z \| tar --null -czf <out> -C <wt> -T -` | `-C` must come before `-T -`; options after the file list do not apply |
| Ignored files | List `git ls-files -o -i --exclude-standard --directory`, expand directories, tar them | Ignored paths hold user data: fuzz corpora, `tasks/`, `tmp/`, `.outline/` notes. Never skip them as "build output" |
| Large files | No size cutoff | A `-size -64M` filter silently dropped files |
| Read failures | Never use `--ignore-failed-read`; fail the run | |
| Skipped-by-name dirs | Exclude only dirs with `CACHEDIR.TAG` or `.rustc_info.json`, plus `__pycache__`, `.ruff_cache`, `.pytest_cache`; archive every other skipped dir in full | `.lake`, `.sloplint`, nested `kani-*` copies had no marker |
| Copies of shared corpora (`.references/`, `reference-corpus/`) | Hash every file (xxh128) against the main copy by content; archive files whose hash main lacks | Path+size equality is not proof; all 27 `.references/` copies differed |
| Nested git repos (`.git` dirs below the worktree) | For each ref tip: if the counterpart repo has the object, add a ref there (`refs/archive/nested/<name>/<n>`) and read it back; else `git bundle create --all` plus `git bundle verify` | Object existence (`cat-file -e`) is not retention; `git gc` prunes unreferenced commits |
| `git ls-files` internal error | Fall back to archiving every non-build file in that checkout | |

## Verification rules

- Each tar's entry count (`tar -tf \| grep -vc '/$'`) must equal its file list line count.
- Parallel hashing: each `xargs -P` worker writes its own part file; concatenate after. Writing to one pipe interleaves lines and produces garbled paths.
- Reject any hash line whose hash field is not the expected length.
- Counting with `cmd | grep -q .` under `set -o pipefail` gives false misses: `grep -q` exits early and the producer dies with SIGPIPE. Count with `wc -l` instead.
- Read-only directories inside corpora block `rm`; `chmod u+w` directories only after every gate passes, never files.
- Removal is not undoable. Check `ls <dir> | wc -l` and `git worktree list` after any interrupted run, and note which checkout was partly deleted before content checks existed.

## After removal

- On ZFS, `df` does not drop at once: watch `zpool get freeing <pool>`. Check `usedbysnapshots`; snapshots keep the space.

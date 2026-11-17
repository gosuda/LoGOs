---
name: split-commits-by-hunk-under-boot-guards
description: 'Use when several unrelated concerns land in one file and must become atomic commits, especially when a boot-time cross-registry guard forces two distant edits into the same commit, or when the difftastic external diff driver breaks machine-readable git diff. Covers patch and machine-read extraction with the patch-free check inventory.'
---

## When this applies

One dirty file carries two or more concerns (a version bump plus a dead-entry
removal, a behavior change plus a doc fix) and the repo demands one concern per
commit. Two traps make the naive approach fail.

## Trap 1: the external diff driver hides the patch

A repo or global config that sets `diff.external` (difftastic is the common
case) makes `git diff` emit human-readable output, empty output, or die:

```
error: cannot run : No such file or directory
fatal: external diff died, stopping at src/config.py
```

`git -c diff.external=` does not fix it; the empty value is still run as a
command (verified: `cannot run : No such file or directory`). `--no-ext-diff`
is a **subcommand** flag, not a `git` flag:

```bash
git --no-pager diff --no-ext-diff -U0 -- path      # correct
git --no-pager --no-ext-diff diff -U0 -- path      # unknown option
```

Every machine-read of a diff in such a repo needs `--no-ext-diff`.

## Mode: patch and machine-read extraction

Force unified output for patches:

```sh
git diff --no-ext-diff > patch.diff
git diff --cached <base> --no-ext-diff > patch.diff
git show <sha> --no-ext-diff
```

- `--no-ext-diff` alone is sufficient under `diff.external=difft` (verified); `-c diff.external=''` adds nothing and fails standalone.
- The `c/`/`w/`/`i/` path prefixes in the output are mnemonic config: `git apply -p1` strips them fine.

Machine-readable checks that don't need the patch:

- `git show <sha> --stat`: file list + line counts, no diff body.
- `git show <sha>:<path>`: the file's content at that commit (settle worktree-vs-commit disputes).
- `git diff --cached --stat`, `git status --short`: staged state.
- `git log --oneline`, `git reflog`: history.

For human review of a hairy refactor, plain `git diff` (difft) is fine. Just never feed it to `git apply`, `patch`, or a script expecting `@@` hunks.

## Trap 2: `-U3` merges concerns into one hunk

Two edits less than ~6 lines apart share a hunk and cannot be staged apart.
Split with `-U0` and stage with `--unidiff-zero`:

```python
def split_hunks(path, ctx="0"):
    d = run("git", "--no-pager", "diff", "--no-ext-diff", f"-U{ctx}", "--", path)
    head, hunks, cur = [], [], None
    for ln in d.splitlines(keepends=True):
        if ln.startswith("@@"):
            if cur is not None: hunks.append(cur)
            cur = [ln]
        elif cur is None: head.append(ln)
        else: cur.append(ln)
    if cur is not None: hunks.append(cur)
    return "".join(head), ["".join(h) for h in hunks]

def stage(path, idxs, ctx="0"):
    head, hs = split_hunks(path, ctx)
    patch = head + "".join(hs[i] for i in idxs)
    name = write_temp(patch)                       # inside the repo
    run("git", "apply", "--cached", "--unidiff-zero", name)
```

Print each hunk's changed lines before selecting indices; index drift after the
first commit is silent and stages the wrong line. Re-read the hunk list after
every commit, because indices renumber.

## Partition by contract, not by file region

The split is wrong when it is drawn on line distance. Draw it on what must be
true at each commit:

- A cross-registry boot guard (a startup check asserting one table's key set
  equals another's, minus an exempt set) forces every table touched by one
  concern into the **same** commit. Splitting them leaves an intermediate
  commit that raises at import, so `git bisect` and CI see a broken tree.
- Each concern carries its own test edits in the same commit, so every commit
  is green in isolation.
- A registry entry that a structural pin exempts moves between tables rather
  than being deleted: check the exemption set before assuming a row must go.

## Verify before pushing

Run the full gate set on the final tree, then confirm each commit stands alone
when a boot guard is in play:

```bash
git rebase --exec 'uv run python -c "import src.config"' origin/main
```

Cheaper substitute when the rebase is heavy: confirm that no commit touches one
guarded table without the other, by reading `git show --stat` plus the guarded
symbol names.

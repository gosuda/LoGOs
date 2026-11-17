---
name: reconcile-concurrent-author-push
description: 'Use when `git push` is rejected because the PR author or a bot already pushed fixes for the findings being repaired: diff finding-by-finding, drop redundant commits, tag before reset, keep genuine deltas, and never force-push. Not for reply collisions or the moved-head abort. Use post-staged-pr-review-replies.'
---

# Reconcile a concurrent author push

The branch under repair has an unpushed fix set when the remote moves. `git push` rejects with `the remote contains work that you do not have locally`, and the new remote commits fix the same findings. This is redundancy adjudication, not a merge conflict: most of the local work is now duplicate, and force-pushing would destroy the author's commits.

## Procedure

1. Never force. Diff their work against yours, finding by finding:

```bash
git fetch origin <branch>
git rev-list --left-right --count origin/<branch>...HEAD   # left=theirs, right=yours
git log --oneline HEAD..origin/<branch>
git diff --stat HEAD...origin/<branch>
```

   The `--stat` file list is the key artifact. Any file changed locally but absent from it is a gap they missed, and that is where the remaining value is.
2. Read their version of each file touched, and build an explicit verdict table:

```bash
git diff HEAD...origin/<branch> -- <file>
git show origin/<branch>:<path>   # when the diff is too interleaved to read
```

| Their fix vs the local one | Action |
|---|---|
| Identical or equivalent behavior | Drop the local version. |
| Local is only stylistically nicer (refactor, not fix) | Drop it. Churning their code for taste is not a fix. |
| They missed the finding entirely | Keep: genuine delta. |
| They fixed it but shipped no test | Keep the test only, adapted to their markup and API. |
| Their fix introduces a new defect | Keep a fix for the new defect, and say so plainly. |

   The common trap is keeping the local version because it was written locally. Equivalent behavior means drop.
3. Stand down reversibly. Tag before discarding so abandoned work stays reachable, then reset:

```bash
git tag local-redundant-fixes HEAD
git reset --hard origin/<branch>
```

   This is the one place `reset --hard` is correct: the local commits are deliberately abandoned in favor of upstream, and the tag makes them recoverable. Report the tag name.
4. Find what they missed. A commit touching a file does not mean they fixed every instance. Grep the whole class of defect across the tree, not just the files in their diff:

```bash
git diff --name-only HEAD...origin/<branch>   # what they touched
grep -rn "<the defective pattern>" <all candidate files>   # what still carries it
```

   Sibling docs and parallel code paths are where the gap lives. The author often fixes two of three docs describing the same flow, and the third still tells readers to run a command that now fails.
5. Prove the remaining gap is real before fixing it. Reproduce it against the built artifact and capture the error, then fix and re-run to capture success. Do not fix a gap only reasoned about.
6. Re-verify on the rebased tree, then push plain. Their commits changed the baseline the earlier runs validated, so everything must be re-proven. Re-run the reproduction that justified the finding on their code, and mutation-verify each kept test against their implementation, not the local one.
7. Re-check the race immediately before pushing, because it repeats:

```bash
git fetch origin <branch> && git rev-list --left-right --count origin/<branch>...HEAD   # expect 0 on the left
git push -u origin HEAD
```

   A non-zero left count means they pushed again: return to step 1.
8. Report the overlap plainly. State which local commits were dropped and why, in a table. Quietly discarding them and reporting only what shipped hides the collision. The reader needs to know it existed and that it was not fought over.

## Traps

- `git checkout <file>` during mutation testing reverts the uncommitted fix, not just the mutation. Back the file up with `cp` first and restore from the copy: the tests still pass, so nothing alerts.
- A shallow clone makes `git show --stat --name-only HEAD` list the entire tree, because HEAD has no parent. Verify a file shipped with `git log -1 -- <path>` instead.
- A kept test was written against the local markup. Re-run and re-mutate it against their implementation, or it pins nothing.
- Scope UI selectors by a stable neighbor, not a label that changes when activated (`Copy TCP` becomes `Copied!`): a name-based query starts matching siblings. Use `within(row)`.
- A mutation-verified regression test on their implementation is the highest-value delta: authors fixing a review finding rarely add one.
- Structural review findings (PR splits, description gaps) are the author's call: restate them once in the report instead of editing their branch.

## Verify

The final fetch shows `git rev-list --left-right --count` at zero remote-only commits, and the push succeeds without force. The report table accounts for every local commit as kept, dropped, or adapted.

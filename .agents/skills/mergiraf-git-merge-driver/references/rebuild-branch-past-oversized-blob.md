---
name: rebuild-branch-past-oversized-blob
description: 'Use when a git push is rejected by a pre-receive hook for an oversized blob, or when rebuilding a pull request branch whose history holds a large generated artifact. Not for a branch cut from the wrong base or a retargeted pull request. Use verify-pr-base-and-range.'
---

# Rebuild a branch past an oversized blob

A push rejected with `pre-receive hook declined` and a `gh.io/lfs` hint means some blob in the branch's ancestry exceeds the remote's hard limit, 100 MB on GitHub. Push sends every object in the lineage, so `git rm --cached` on the tip does nothing: the historical commits still reference the blob.

## Procedure

1. Diagnose in one pass:
   ```bash
   # Which blobs are over the limit, and in which commit range?
   git rev-list <base>..<head> --objects \
     | git cat-file --batch-check='%(objecttype) %(objectname) %(objectsize) %(rest)' \
     | awk '$1=="blob" && $3>100000000 {print $3, $4}' | sort -u

   # Is the base itself already clean? (if not, the problem is upstream of you)
   git rev-list <base> --objects \
     | git cat-file --batch-check='%(objecttype) %(objectname) %(objectsize) %(rest)' \
     | awk '$1=="blob" && $3>100000000 {print $3, $4}' | sort -u
   ```
2. Classify the file. A generated artifact, such as a ledger, a lockfile-of-record, build output, or a dataset, should never have been tracked. A real source file needs LFS or a genuine content decision, so stop and ask.
3. Take the whole tree of the good commit, drop only the offending file, on a branch rooted at the current base:
   ```bash
   git checkout -b <new-branch> origin/main
   git checkout <good-commit> -- .          # whole tree, not selected paths
   git rm --cached -q <oversized-path>
   printf '%s\n' '<oversized-path>' >> .gitignore
   git add .gitignore
   ```
4. Prove the result before committing:
   ```bash
   # Tree must differ from the good commit ONLY by the artifact and .gitignore
   git diff --name-status <good-commit> --cached

   # Nothing staged is near the limit
   git diff --cached --name-only origin/main | while read -r f; do
     printf '%s %s\n' "$(git cat-file -s "$(git rev-parse ":$f")")" "$f"
   done | sort -rn | head -5
   ```

   The first output must be exactly `M .gitignore` and `D <oversized-path>`. Anything else means the wrong tree was grabbed.
5. Verify like a new branch, because it is one. Never carry over numbers measured on the old working tree. Re-run the build and the suite on the new branch, for example `cargo check --workspace --all-targets` plus the project test command, before claiming anything.
6. Push with `git -c push.followTags=false push -u origin <new-branch>` so unrelated local tags do not ride along.

## Traps

- Selective file copy onto a moved base produces a branch that does not compile. Module roots declare files never copied, and callers reference symbols added in skipped commits. The failure is silent at the git level and appears only at build time. A pull request opened from it quotes a passing suite measured in a different working tree. Measure the gap before trusting a selective copy:
  ```bash
  git diff --name-only <base> <head> | wc -l
  git log --oneline <base>..<head> | wc -l
  ```
- `git filter-branch` or `filter-repo` to strip the blob has a far larger blast radius than one squashed commit on the current base. This holds even when a clean re-root is available. Rewriting shared history routes around a push-size issue.
- `git rm --cached` alone on a branch descended from the offending commit leaves the blob in the ancestry, and the push fails identically.
- Adding the artifact to `.gitignore` without proving the new branch's ancestry is clean does not fix the push.

## Close the loop

- When a broken pull request was already opened, close it with a comment. State why it was wrong and that its quoted verification did not hold for that branch. Delete its branch. Do not silently force-push over it, because the wrong claim is already in the review record.

## Verify

`git diff --name-status <good-commit> --cached` shows only the artifact removal and `.gitignore`, and the size scan shows nothing near the limit. The build and test suite pass on the new branch.

---
name: split-mixed-commit-entangled-hunks
description: Split an already-committed mixed blob into atomic commits when repair hunks are entangled with bulk renames inside the same files; hunk-staging and git split fail there.
---

Use when a commit bundles defect repairs with bulk renames (or other unrelated concerns) inside the same files, and `git add -p`/`git split` cannot isolate the repair lines because they share hunks.

## Procedure

1. Classify every change in the blob: repairs (few lines, defect fixes) vs the bulk concern (renames, formatting). Repairs are what must land first.
2. Save the final versions of each repair-containing file aside: `cp <file> /tmp/final_<name>.rs`.
3. `git reset --mixed <parent>` — moves HEAD back, keeps worktree. Files stay modified.
4. `git checkout -- <repair-files>` — restores them to parent content. Bulk-only files are untouched.
5. Apply ONLY the repairs to the restored files (edit tool). Verify each repair is a diff vs the parent, not vs the final.
6. `git add <repair-files>` + commit C1. The staged diff is exactly the repair lines.
7. `cp /tmp/final_<name>.rs <file>` — restore wave versions for the affected files.
8. Commit remaining concerns separately (C2, C3...). `git add -A` on the last commit catches all bulk changes.
9. Verify: `git diff <original-blob-sha> HEAD` MUST be empty — proves the stacked commits reproduce the blob's tree exactly.

## Traps

- `git reset --mixed` then `git checkout --` restores from the NEW index (= parent), not from the blob — correct.
- Staging a restored+repaired file captures its whole diff vs parent, which is only the repairs — safe.
- A baseline snapshot (e.g. /tmp/hz-before) may predate MORE than the blob (earlier waves); always locate repair sites in `git show <parent>:<file>`, never in the snapshot.
- If a documented repair can't be found in the diff, grep the raw identifier corpus-wide — it may live in a different file than the notes claim.

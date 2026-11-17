---
name: verify-edit-actually-applied
description: "After any programmatic file edit, prove it landed at the intended path in the intended checkout; use when edits go through shell chained cd, python heredocs, or sibling git worktrees."
---

# Verify an edit actually applied

A failed edit command can print success text and change nothing, or change a
different checkout. Both cost more turns than the edit.

## Never chain `cd` with the edit

Some harness shells fail the `cd` builtin:

```text
cd repo && python3 - <<'EOF' ... EOF
error: command not found: __zsh_like_cd
```

With `&&` the editor never runs. Without `&&`, the editor runs in the session
cwd, which is often a **sibling checkout** that contains the same relative
paths, so the edit lands somewhere plausible and wrong.

Rules:

- Pass the working directory as the tool parameter, never as `cd`.
- Inside a script, build every path from one absolute root constant.
- Do not rely on `&&` to gate an edit on a directory change.

## Prove the write, do not assume it

After every programmatic edit, in the same turn:

1. Re-read or `grep` the exact edited region and show the new text.
2. If the file is in a git checkout, `git status --porcelain -- <path>` must
   list it.
3. If a second checkout exists, `grep` both for the new token. A count of zero
   in the target and a nonzero count in the sibling means the edit went to the
   wrong tree.

A tool reporting success, a matched anchor, or a printed confirmation line is
not evidence that the bytes changed on disk.

## Repair the wrong-tree write

When the edit landed in the sibling checkout:

1. Port the intended hunks into the target with absolute paths.
2. Restore only those exact paths in the sibling, after reading the diff and
   confirming it holds nothing but the stray edit.
3. Never restore a directory or use a broad pathspec: the sibling may carry
   unrelated work.

## Recovery when an edit lands in the wrong region

Anchor-based replacement that eats a `}` or a whole module means the end
marker was found in the wrong place. Do not patch the damage incrementally.
Restore the file from git (`git checkout -- <path>`), then re-apply the one
intended change against text you have just read.

---
name: prompt-stack-parent-checkout-care
description: 'Use when the parent checkout of the ODIN prompt-stack submodule has stray writes or git fails there with EACCES. Covers the no-.git restore and worktree routing.'
---

## When

The ODIN prompt-stack repo (`/home/alpha/.claude/claude`, git submodule) has stray
uncommitted writes in the parent checkout, or a git command there fails with
`Permission denied` on `.git/modules/claude/...`.

## Facts

- All real work happens in the worktree clone `.outline/worktree/prompt-stack/`
  (own `.git`, fetch/push work). The parent checkout is a stale viewing copy.
- From the omp sandbox, every write into the parent's git dir fails (EACCES on
  `index.lock`, `FETCH_HEAD`), so `git checkout --`, `git stash`, `git pull`,
  and `git commit` cannot run there. Read-only git (`status`, `log`, `diff`,
  `show`) works.
- Stray worker writes land in the parent when a step edits files by path while
  the reviewed versions are committed in the worktree (happened 2026-09-04 and
  2026-09-05).

## Procedure

1. Classify strays with `git status --short` and `git diff` in the parent.
   Confirm they duplicate content already committed on the worktree branch
   (compare against `git -C .outline/worktree/prompt-stack show <ref>:<path>`).
2. Archive first: `git --no-pager diff -- <paths> > <session-local>/parent-checkout-stray-writes-N.diff`.
3. Tracked strays: restore HEAD content with plain file writes, which never
   touch `.git`:

   ```sh
   git show HEAD:<path> > /tmp/r.tmp && mv /tmp/r.tmp <path>
   ```

4. Untracked strays: `rip -f <paths>` (recoverable with `rip -u`), never plain
   `rm`. Preserve files the user created (check mtime against the session
   window; e.g. `vtest2.c` was deliberately kept).
5. Verify: `git status --short` in the parent prints nothing.

---
name: complete-claude-submodule-publish
description: 'Use when the parent `~/.claude` gitlinks are stale after pushing an ODIN submodule. Finish the publish by bumping them, because the parent still resolves to the old commit and a fresh clone gets none of the work. Not for landing the submodule work itself, whether as plain commits or a feature branch with a PR. Use `odin-plugin-land-commits`.'
---

# Complete a claude submodule publish

Pushing the submodule is only two thirds of the publish. The parent `~/.claude` repository tracks each submodule by gitlink, and that pointer does not move when the submodule is pushed. Stop there and a fresh clone of the parent still resolves to the old commit.

## Contract

| Field | Bound contract |
|---|---|
| Trigger | `~/.claude/claude` or `~/.claude/outline-driven-development` was pushed and the parent gitlinks are stale. |
| Authority | Local git plus a plain GitHub push after the user authorizes it. No force variant. |
| Side effect | One parent commit updating the moved gitlinks. |
| Done | The parent gitlinks show the pushed SHAs and `heads/main`. |

## Procedure

1. Push every submodule first. The parent commit records SHAs that must already exist on their own remotes. Otherwise any clone of the parent gets a gitlink that resolves to nothing.
2. In a clone of `~/.claude`, run:
   ```bash
   git fetch origin main
   git log HEAD..FETCH_HEAD --oneline
   git diff --submodule=short
   ```
   The `git log` output should be empty if the parent is current. The diff shows the old to new pointers.
3. Stage only the gitlink paths that moved. Never `git add -A` in the parent. It sweeps in unrelated working-tree churn from every other submodule. One commit when both moved: subject `Update claude and outline-driven-development submodules`. Use `Update claude submodule` when only one moved.
4. Push only after the user authorizes it in plain words. Use `git push origin main` with the explicit refspec. Never any force variant.
5. Verify with `git submodule status`. Each line must show the pushed SHA and `(heads/main)`.

## Non-fast-forward recovery

- The submodule push is rejected as non-fast-forward.

```bash
git fetch origin main
git log HEAD..FETCH_HEAD --oneline
git diff HEAD..FETCH_HEAD --stat
git rebase FETCH_HEAD
git push origin main
```

Never force. A lease guards against a stale overwrite and guards nothing against a rewrite that was intended. Rewriting a branch with an open PR strands every inline review comment on commits that no longer exist.

Rebasing onto upstream doctrine commits can widen an unrelated `check-carriers` failure. Those commits change `system-prompt-baseline.md` while the external home-directory carriers do not move with it. Prove the drift is not from this change with `git log -3 --oneline -- system-prompt-baseline.md` before calling it pre-existing. Say which carriers changed rather than calling the failure unchanged.

## Verify

- `git submodule status` in the parent shows the pushed SHA and `heads/main` for each updated gitlink.
- The parent commit contains only gitlink changes.

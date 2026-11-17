---
name: subagent-git-clone-safety
description: "Use when dispatching subagents that build, cherry-pick, rebase or commit in scratch clones or worktrees of a shared repo; prevents writes landing in the main checkout and lost WIP."
---

# Subagent git and clone safety

Failure modes observed in long multi-agent campaigns, and the rule that prevents each.

## Isolation
- Give each writing agent its own clone: `git clone --no-checkout <src> <dir>/repo && git -C <dir>/repo checkout --detach <sha>`. Do not use `git worktree add` for agents. A killed `worktree add` left a plain directory, and a later `git -C <that dir> am` ran against the parent repo and committed onto main.
- Before every git write (am, commit, reset, checkout, cherry-pick, rebase), check `git -C <dir> rev-parse --show-toplevel` prints the intended clone. Stop if it does not.
- Require absolute paths for every file edit. A relative path once landed in the main checkout.
- Pass `--manifest-path <clone>/Cargo.toml` and a per-clone `CARGO_TARGET_DIR` to every cargo call. Cargo run from a non-workspace directory picks up the parent workspace.
- One writer per clone. Stop the old agent before handing a clone to a new one, and tell the new one to check that no cherry-pick or rebase is in progress.
- Never `pkill cargo`. That kills other agents' builds. Stop processes by PID only.

## Saving work
- If `diff.external` is set globally (difft), `git diff` prints display output that `git apply` cannot read. Always save WIP with `git diff --no-ext-diff --binary > file` before any reset, abort or `reset --merge`.
- Keep scratch worktrees off tmpfs (`/dev/shm`) for anything that must survive a reboot. Commit a WIP checkpoint on a scratch branch.
- `git rebase --update-refs` moves other branches that point into the range. Check them afterwards, and restore them with `git branch -f` if needed.

## Gates
- Ask subagents to quote the exact command and result line for every pass or fail claim, then re-run the decisive gates yourself before landing.
- Use `TMPDIR=/dev/shm` when `/tmp` is a quota-limited tmpfs shared by many builds.
- When a parent commit is green but splitting it into concern commits fails to compile, split by hand-editing toward the final file versions. Accept the split only if `git diff --no-ext-diff <old> <new>` is empty.

## Approvals
- An ask that times out counts as no. Do not act on `auto-selected after timeout` for history rewrites, deletions or outward writes.

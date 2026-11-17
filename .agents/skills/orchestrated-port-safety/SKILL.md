---
name: orchestrated-port-safety
description: "Use when orchestrating parallel subagents that port, rebase or cherry-pick a commit series across divergent branches in scratch clones or worktrees."
---

# Orchestrated port safety

Rules learned from a long multi-agent port of a commit series onto a divergent integration stack.

## Isolation
- Give each agent its own clone made with `git clone --no-checkout` plus `checkout --detach`. Avoid `git worktree add` for scratch work. A killed `worktree add` leaves a plain directory without `.git`, and a later `git -C <dir> am` then resolves to the PARENT repo and commits onto main.
- Before any git write, require `test "$(git -C <dir> rev-parse --show-toplevel)" = "<dir>"`.
- One writer per tree. When you replace a stalled agent, stop the old one explicitly first. Two agents in one worktree abort each other's cherry-picks.
- Never `pkill -f cargo`: it kills every agent's builds. Stop processes by PID.
- Put scratch trees on persistent disk, not /dev/shm. A reboot wipes /dev/shm.
- Pass `--manifest-path <clone>/Cargo.toml` and give each clone its own CARGO_TARGET_DIR.

## Patches and WIP
- If a global `diff.external` (difft) is set, always pass `--no-ext-diff --binary` when saving a diff. Otherwise the "patch" is unappliable display output.
- Save WIP as a real patch BEFORE any `reset --merge` or abort.
- An exported patch made from a copy of someone's dirty tree includes their hunks. Copy the file wholesale after checking it has not diverged, instead of `git apply`.

## Porting strategy
- A dependent writer chain cannot be ported by concern-grouped cherry-picks: middle commits do not compile without later ones. Port in writer order, or apply the NET diff (`git diff <base> <writer-tip>`) and then split it by hand into concern commits whose final tree equals the net tree (`git diff` empty).
- Record merge rules per subsystem ("writer wins X, stack wins Y") in every brief, so agents do not ask again.
- Fresh agents stall around 200-380 requests. Keep a STATUS file with the exact next step, and restart from it rather than resuming a full-context agent.

## Verification
- Do not trust per-commit gate claims. Recheck tree hashes (`rev-parse HEAD^{tree}`) and rerun gates on the final tip yourself.
- Gate scripts under `set -euo pipefail`: wrap summary greps with `|| true`, or a successful gate with no matching line aborts the script.
- Run tests with `TMPDIR` on a filesystem with free quota, for example /dev/shm. A full /tmp tmpfs quota shows up as "Disk quota exceeded" test failures.
- Draft commits measured before a refactor are not the commits on main. Name the measured draft revision in the message rather than claiming the main commit was measured.

## Approvals
- An ask answer marked "auto-selected after timeout" is NOT approval. History rewrites, deletions and pushes need an explicit answer.

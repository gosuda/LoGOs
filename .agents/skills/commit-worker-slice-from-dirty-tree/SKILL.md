---
name: commit-worker-slice-from-dirty-tree
description: "Use when several parallel workers edit one git checkout and the lead agent must commit one worker's slice as one verified concern, with explicit paths and proof from a clean worktree."
---

## Procedure
1. List the worker's exact changed paths from its report. Run `git status --short` and compare. Foreign dirty files stay out of the slice.
2. For a file that mixes your slice with another worker's hunks, build a hunk selector (split `git diff --no-ext-diff -U0 -- <file>` on `^@@`) and apply only the wanted hunks with `git apply --cached --unidiff-zero`. Never guess hunks by grep.
3. Never use plain `git diff` for patches. A configured external diff tool prints presentation text, so `git apply` fails with "No valid patches". Always pass `--no-ext-diff` (and `--binary`).
4. Verify in a clean worktree, not the live tree:
   - `git worktree add --detach /tmp/wt-<name> HEAD`
   - `git diff --no-ext-diff --binary -- <paths> | git -C /tmp/wt-<name> apply`
   - Copy untracked new files into the worktree by hand.
   - Run `RUSTC_WRAPPER= CARGO_TARGET_DIR=/tmp/cargo_wt cargo nextest run --locked -p <crate>` and `cargo check --locked --workspace --all-targets`.
5. If a manifest hunk lands in the wrong place (zero-context hunks can), fix it in the worktree and re-run `cargo metadata --offline`. Do not stage a Cargo.lock hunk by hand. Take only the lock hunks for packages the slice adds or removes, and confirm the worktree parses the lock.
6. Stage explicit paths only, commit with the repo format (subject, body, sync impact a/b/c), then `git worktree remove --force /tmp/wt-<name>`.
7. Do not commit workers' mutation-probe states. Check that probes were reverted (search for `if false &&` and similar).

## Pitfalls
- Advisor warnings that call a commit unsafe because other workers are still running are noise when the slice is verified in a clean worktree.
- `cd` inline fails in this shell. Use `git -C` and `env -C`.

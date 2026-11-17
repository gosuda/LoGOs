---
name: pr-review-round-landing
description: "Land a PR review-repair round: pick parallel worker commits onto the live head, fold fixes, remap staged reply shas, gate once, then write remotely in a safe order."
---

# PR review round landing

Use after review repair workers (each in its own detached worktree) have finished and the PR needs one pushed head plus replies. Pair with `resolve-pr-comments` for the census, reply and resolve scripts.

## 1. Pick worker commits
- Pick with `git cherry-pick $(git -C <wt> rev-list --reverse <base>..HEAD)` onto the live head. Run `git status --porcelain` after each pick.
- Resolve conflicts by reading all three sides (`read <path>:conflicts`). Two workers can change the same enum or match arm. Drop a variant only if the other side deleted it; verify with grep that the name is gone.
- A worker that edited the main checkout leaves it dirty: confirm `git status --porcelain -uall` is clean before picking.

## 2. Format and fold
- Run `cargo fmt --all` once on the union. Fold each file's diff into the commit that last touched it: `git commit --fixup=<sha> -- <file>`, then `GIT_SEQUENCE_EDITOR=true git rebase -q --autosquash <base>`. Never add one repo-wide format commit.
- Regenerate generated indexes (contract index, extracted proofs) in their own commit after all picks.

## 3. Gate the union once
- Never trust an exit code read after a pipe (`| tail` reports tail). Run the command bare, or save to a log and print `$?` first.
- Run workspace tests on a quiet host. A failure that passed in isolation needs an A/B at the baseline commit: for proptest, copy the `.proptest-regressions` file into the baseline tree first, or the A/B explores fresh cases and proves nothing. Delete the generated regression file before committing.
- Check each commit builds alone: loop `git checkout -f <sha>` in a throwaway worktree and run `cargo check --workspace --all-targets -q`.
- Run the repo's proofs stage when a touched module owns a proof or model file. Match by owner module, not by whether the model file itself changed. Record a lane that cannot run as a gap, never as skipped.

## 4. Re-stage texts after any history rewrite
- Autosquash renames commits. Build old-to-new sha maps by commit subject (`git log --reverse --format='%H %s'` before and after) and rewrite every sha in verdicts, replies, top-level comments and the PR body with a regex over 7 to 40 hex tokens that are prefixes of an old sha.
- Recompute counts (commits, files, lines, clause totals) from git and the index file, never from memory.
- A check evidence line must name the head it ran on. Drop any "green" claim that a later run contradicted; list intermittent failures with their test names and the baseline result.

## 5. Remote writes, with approval of exact text
- Order: plain push, then thread replies and resolves (resolve only `fixed`), then top-level comments, then reply edits, then the PR body (it names the new head).
- Before each edit, read the live body or comment and require it to equal the staged old text. Before the body edit, rebuild the diff against the live body and compare it with the approved diff.
- Sleep at least 1 s between writes. A 403 or 429 stops the batch.
- Read back every posted body and compare it. The census script can undercount top-level comments; use `gh api repos/<o>/<r>/issues/<n>/comments` as the count.

## 6. Verdict hygiene
- Verify advisor claims about the reference implementation (for example a size constant or a negation rule) against the pinned source before acting on them. Quote file:line.
- When a worker report lists defects outside its verdict file, stage them as author-visible comments instead of dropping them.

---
name: land-review-fix-round-split-commits
description: "Use when landing a subagent's multi-mechanism review-fix round onto a stacked PR branch: stale-base rebase, splitting an interleaved diff into one-mechanism commits, gate and mutation proofs, push, and thread replies. Covers the patch-splitter tool and its limits."
---

# Land a review-fix round as mechanism commits

A fixer agent returns a dirty worktree with several fixes for one PR's review
threads. Land it as one commit per mechanism, gated and mutation-proved, on the
branch's fresh tip.

## Loop

1. Survey the dirty set: `git -C <wt> status --short` must equal the fixer's
   `files_changed`. Fixers have shipped false-green trees: a missing struct
   field, denied lints (`expect()`), compile breaks in a narrowed scope, and
   dropped test fixtures. Expect to repair before landing.
2. Check base freshness: `git -C <wt> fetch -q origin <branch> && git -C <wt>
   rev-list --left-right --count HEAD...origin/<branch>`. A nonzero right side
   means the branch was restacked after the worktree was cut. If the fixer's
   work is uncommitted, fold it into one temp commit, then
   `git rebase --onto origin/<branch> HEAD~1`, then `git reset --mixed
   origin/<branch>` to re-split against the fresh base. Re-gate and re-prove
   mutations on the final tree; never trust proofs taken on the stale base.
3. Split the diff into mechanism commits (below).
4. Gate: `bash scripts/ci-pr.sh fmt`, `bash scripts/ci-pr.sh clippy`,
   `cargo nextest run -p <crate>` under the P0 env
   (`env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR
   CARGO_TARGET_DIR=$HOME/.cache/<lane>-target
   TMPDIR=$HOME/.cache/<lane>-tmp`). Print RCs unmasked.
5. Mutation-prove each new guarded test: snapshot the file, neuter the guard to
   the pre-fix behavior, run the test (must fail, rc 100), restore from the
   snapshot, verify sha256 identity. Never `git checkout --` a file that
   carries uncommitted work.
6. Push (fast-forward if the commits sit on the fetched tip; `--force-with-lease`
   after a rebase), reply to each addressed review thread with its fix SHA, then
   one consolidated comment listing the commits, the pinning tests, and the
   evidence. Out-of-scope threads get named, not answered.

## Splitting an interleaved diff

One mechanism per commit; each commit builds and its own tests pass. When the
fixer interleaved mechanisms inside one file or one hunk:

- Prefer direct file staging when whole files map to one mechanism.
- For one file carrying several mechanisms, generate per-change-group patches
  with the splitter below (see the script note), then stage per commit.
- Patch-mechanics limits, learned the hard way:
  - The host's external diff driver (difftastic) breaks machine-readable
    `git diff`; always diff with `--no-ext-diff`.
  - Two contiguous additions (no unchanged line between) merge into one run at
    any gap; separate them at a content boundary (a named function's doc line).
  - A run's context window must clamp to the neighboring changed lines, or the
    patch silently carries another run's changes.
  - Patches generated from a snapshot carry stale line starts once a sibling run
    applies above them. Reliable paths: split the live worktree-vs-index diff
    per step and apply runs bottom-up, or stage whole files directly.
  - When a collapse is cheaper than the mechanics (two fixes to one bookkeeping
    concern), make one commit whose body names both and pins both tests.

## Harness traps that recur

- Bash cannot `cd` (missing `__zsh_like_cd`); use `git -C`, absolute paths, or
  the tool's `cwd` parameter. A probe that silently ran in the wrong directory
  once validated patches against the wrong tree.
- `git status --short` output is the ground truth for what a commit may carry;
  stage explicit pathspecs, never `-A`.
- Single review comments read at `repos/{o}/{r}/pulls/comments/{id}`; replies
  post at `repos/{o}/{r}/pulls/{n}/comments/{id}/replies`.
- `git apply --cached --recount` accepts hand-shifted hunk starts; exact
  fidelity proof after splitting is `git diff --no-ext-diff <base> | diff -` to
  the pre-split diff: only the operand-prefix labels (`i/` vs `c/`) may differ.

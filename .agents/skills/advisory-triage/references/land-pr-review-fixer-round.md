---
name: land-pr-review-fixer-round
description: "Use when landing a PR review fixer's returned dirty worktree onto its stacked campaign branch: gate, mutation-prove each new guarded test, recover a stale base after a restack, split interleaved mechanisms into per-concern commits, push with lease, and reply to review threads with final SHAs."
---

# Land a PR review fixer round

One procedure for landing what a fixer left uncommitted in a PR worktree
(e.g. `.outline/pr-wt/<id>` for PR `decomplexify/<id>`). Run the steps in
order; each step names its proof.

## 1. Gate the returned tree

Run one gate script under the P0 environment
(`env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR
CARGO_TARGET_DIR=$HOME/.cache/btcrs-wt/<id>-target
TMPDIR=$HOME/.cache/btcrs-wt/<id>-tmp`): `bash scripts/ci-pr.sh fmt`,
`bash scripts/ci-pr.sh clippy`, then `cargo nextest run -p <touched-package>`.
Print each exit code with `printf 'STEP_RC=%s\n' "$?"` (never `echo`), and
read the echoed codes — the process exit code only proves the script ran.

## 2. Mutation-prove each new guarded test

Per test: snapshot the guarded file (copy, record sha256), neuter the guarded
behavior back to its pre-fix form (exactly one string replacement; abort if
the old string is not unique), run the single test (nextest name filter), and
require failure at the test's own assertion (rc 100 with its panic text).
Restore from the snapshot inside `finally`, then require the restored hash to
equal the recorded one. `git checkout --` is forbidden while the file holds
uncommitted work. A cycle whose test passes under its neuter is a failed
proof. Re-run the cycles after any rebase so the evidence covers the pushed
tree.

## 3. Check for a stale base (restack disease)

`git -C <wt> fetch origin decomplexify/<id>` then
`git -C <wt> rev-list --left-right --count HEAD...origin/decomplexify/<id>`.
A nonzero right count means the remote branch was restacked under the fixer,
and a naive push would replace the restacked tip. Recovery: stage the fix
round as one temp commit (explicit pathspecs, never `git add -A`), then
`git rebase --onto origin/decomplexify/<id> HEAD~1` so only the temp commit
replays onto the fresh tip, resolve conflicts once, re-gate and re-run the
mutation cycles on the replayed tree. Sweep every live PR worktree the same
way; other fixers' worktrees are usually stale too.

## 4. Split interleaved mechanisms into per-concern commits

Regenerate the diff with `git diff --no-ext-diff` (hosts with `diff.external`
set to difftastic produce output no machine reads). Mixed hunks block a
per-file split; split at change-group level instead: maximal runs of nearby
changed lines (gap <= 6 context lines) become one patch carrying the file
headers, the hunk header, and up to 3 context lines each side; apply each
with `git apply --cached --recount` (it repairs the line counts). Assign each
run to its mechanism from the fixer's report (function names and field names
are the signature), then commit one concern per commit: capitalized
imperative subject (target 50, hard 71 chars), body wrapped at 72 saying what
and why, no identity trailers. Any subset of such commits compiles when the
new field or seam lands first.

## 5. Push and reply

Push with `git -C <wt> push --force-with-lease origin HEAD:refs/heads/<branch>`
after the fetch in step 3. List review threads with
`gh api repos/<owner>/<repo>/pulls/<n>/comments --paginate`; read one body at
`gh api repos/<owner>/<repo>/pulls/comments/<id>` (GET takes NO pull number,
while replies POST to `.../pulls/<n>/comments/<id>/replies`). Reply to each
thread the fixes address with "Addressed in <sha>: <what changed and the
pinning test>", then post one consolidated comment carrying the mechanism
table, the mutation and gate evidence, and the open-thread accounting. Route
findings on another target's files to that PR's fixer instead of answering
them here.

---
name: multi-worktree-campaign-traps
description: "Use when running a multi-worktree stacked-PR campaign (codemods, rebases, fixup folds, gates, force-pushes): the harness traps that silently rewrite the wrong checkout, fake green gates, or lose fixes in a replay."
---

Traps verified against real damage in a 47-PR stacked campaign (btcrs decomplexify, 2026-09). Each entry: the trap, the detection, the repair.

## 1. ast_edit and relative paths hit the SESSION ROOT, not the worktree
`xd://ast_edit` (and any tool taking relative `paths`) resolves against the session cwd, never the bash tool's `cwd` parameter. A codemod staged "in the worktree" rewrites the user's main checkout instead. Detection: the worktree's compiler still fails on files the codemod claimed to fix; `git status` in the main checkout shows the codemod's files modified. Repair: revert the main checkout EXACTLY (keep the user's own edits — verify against Gate-B-style "main has only the user's files" first), then apply the change in the worktree with absolute edit-tool paths or worktree-scoped `sed` via the bash `cwd`. Never re-run ast_edit expecting a different root.

## 2. A gate launched in the same tool block as a rebase races it
Parallel tool calls in one block: the backgrounded gate compiles the PRE-rebase tree while the rebase rewrites it. The gate reports stale failures (or stale passes). Detection: the gate's errors name files/lines the rebase already moved; a later isolated run is clean. Repair: fold/fixup first, land the rebase, THEN gate (its own call). Never interpret a same-block gate as evidence.

## 3. fixup + autosquash silently loses files in the replay
A `git commit --fixup=<mid-series>` folded into a commit the later commits replay over can drop the fixup's files when those later commits touch the same regions (semantic merge without conflict). Detection: after the autosquash, the gate still fails on the fixed sites, or `git diff <fixup-target>..HEAD -- <file>` shows the fix absent. Repair: verify the FINAL TREE compiles (the gate is the proof), not the fold; re-apply and re-fold if lost.

## 4. Cross-lane API drift after a restack
Sibling lanes were built on synthetic or old-line parents. Restacking one lane onto another's moved tip makes its callers meet changed signatures (constructor parameters, trait method args, flattened struct fields). Detection: the compile enumerates sites (E0061/E0308/E0425); a single run stops at the first error, so re-run until clean. Repair: grep for the OLD call shape to find stragglers the compile never reached; migrate every caller; fold each fix into the commit that changed the signature (the clean-cutover rule).

## 5. Lease-push against the LIVE remote SHA
Worktree `origin/<branch>` tracking refs go stale or vanish (fetch refspecs delete them), so `--force-with-lease` fails "stale info" or a plain push goes non-FF after a rewrite. Repair: `SHA=$(git ls-remote origin refs/heads/<b> | cut -f1)` then `git push --force-with-lease=refs/heads/<b>:$SHA origin <b>`. For a clean FF (remote tip is your base), a plain push is fine.

## 6. Gate-run fmt residue attributes by file owner
A gate's `cargo fmt` leaves unstaged reflows that block the next rebase ("unstaged changes"). Fold them into the commit that owns each file: `git log --oneline <base>..HEAD -- <file>` names the owner. Never sweep unrelated files into one formatting commit.

## 7. Lint ladders fold into owners, never a sweep
A restack's lint fixes (doc backticks, `expect_used` → `ok_or(...)?`, `too_many_lines` → extract a REAL unit, `missing_fields_in_debug`, `items_after_statements`, `too_long_first_doc_paragraph`) belong to the commit that introduced each site. One `--fixup` per owning commit, one autosquash, one gate. The denied set is workspace-wide `-D warnings`; test code may carry a scoped `#[allow(clippy::expect_used)]` where the file already uses that form.

## 8. PR diffs are per-PR-base; the branch must sit on its published parent
Each stacked PR's diff = merge-base(base, head)..head. If the head branch carries the parent's OLD line (synthetic or pre-restack copies), the PR shows unrelated commits. Repair BEFORE the PR: `git rebase --onto <published-parent-tip> <old-parent-boundary>`. Anchor the boundary at the last non-own commit (a "synthetic base" marker or the old parent's copy tip) — anchoring too low sweeps the parent's copies into the replay and conflicts.

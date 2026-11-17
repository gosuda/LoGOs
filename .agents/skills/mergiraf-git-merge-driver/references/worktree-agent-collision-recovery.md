---
name: worktree-agent-collision-recovery
description: 'Use when a shared git worktree is contaminated or work is lost: a rogue or resumed writer edited it, an unexplained reset orphaned commits, a dead-wave plan never landed, or a stash-rescue is needed. Bound the damage, quarantine, rebuild.'
---

# Recover a worktree after an agent collision

A contracted read-only subagent wrote into a live shared worktree, a settled agent resumed and overwrote files, or a reflog shows an unexplained reset. Symptom shapes: expected uncommitted content vanishes, the diff grows beyond the known edit set, test results flip between runs, or HEAD's parent is wrong.
Route by what contaminated or lost the tree: a rogue or resumed writer follows the main procedure below; a parallel wave whose workers died mid-plan follows `mode dead-wave` in step 2; a stash stack audited before final gates, orphaned by `git stash clear`, `git stash drop`, or a deleted `.git/refs/stash` or `.git/logs/refs/stash`, or with `git stash list` empty while work is unconfirmed, follows the stash bullets in steps 2, 4, and 5.

## Procedure

1. Detect and bound the damage with `git log --oneline -5`, `git status --short`, `git --no-pager diff --stat`, `git stash list`, and `git --no-pager reflog -12`. A `reset: moving to <sha>` entry not issued by the operator means a worker moved the branch, and the commit objects survive in the reflog.
2. Identify the writer with `stat -c '%y %n'` on the dirty files against the operator's edit timeline, plus the coordination roster for running or resumed agents. Do not trust idle status, because a force-wrapped agent can wake and execute its own pending plan.
   - `mode dead-wave`: the self-report also lies about what landed, because a worker's final text is a snapshot from before the kill, and re-sending the task repeats the death since the agent died holding a complete plan. Harvest the plan first: read `agent://<id>` or `history://<id>` in full and keep the verified `file:line` targets, each decision with its justification, the intended tests, and the mutation check. The replacement must not relitigate an already-reasoned decision.
   - `mode dead-wave` tree-check: grep each harvested target for the fix's signature, such as a new struct name, a changed field type, or a new error variant. Fully landed: do not re-dispatch, verify it yourself, author the reply, and record that the mutation check was never run. Partly landed: re-dispatch only the remainder and tell the replacement what is already in the tree so it does not redo or revert it. Nothing landed: re-dispatch with the plan.
   - `mode dead-wave` re-dispatch: split the items across several concurrent workers and prefer the faster or cheaper tier, because the heavyweight tier is what died. Open the task with `An earlier agent produced the plan below and exited before editing. Implement it. Do not re-plan.`, paste the plan with its line numbers and say when they were re-verified, carry the dead agent's decisions forward as accepted, and state plainly what already landed and is off-limits.
   - `mode dead-wave` blocking: handle cross-agent blocking centrally; a crate-wide check failing on other agents' partial edits is expected, not a defect, and one agent must never fix another's file. Repair a one-line breakage yourself when it blocks several siblings; otherwise tell the blocked agent to report with the check unrun and name exactly what blocked it. Resolve ownership from the roster: an agent that died without editing owns nothing.
   - `mode dead-wave` resume: prefer resuming when the harness keeps a killed agent live with its context, as `soft request budget exceeded` often does, so `hub send` beats re-dispatch because it keeps the full context. Give the agent a short numbered list of what remains in priority order and tell it to stop after those.
   - Lost stash stack: before final gates or immediately after `git stash clear`, `git stash drop`, or deletion of `.git/refs/stash` or `.git/logs/refs/stash`, audit the live stack. Never assume a stash is landed from `--name-only | head -20` alone:
     ```bash
     git stash list
     for i in $(seq 0 N-1); do echo "=== stash@{$i} ==="; git stash show --name-only "stash@{$i}"; git stash show -p "stash@{$i}" | head -n 80; done
     git --no-pager diff --no-ext-diff stash@{0} <pin-branch> -- <file>
     ```
     Then enumerate unreachable stash commits before anything else with `git fsck --unreachable --no-reflogs 2>&1 | grep commit`, because the fsck output is the last copy of those objects and `git gc` must not run first.
3. Stop the wave: cancel the rogue agent and any sibling still in that working directory with the coordination channel, and close the pool. Send no more dispatches until the tree is clean.
4. Quarantine before touching anything: `git --no-pager diff > /tmp/<incident>.diff` and verify it is a real patch with `grep -c '^diff --git'`. A file captured through a rendered side-by-side view is lossy text, not a patch, and must never be fed to `git apply`.
   - Stash stack: re-anchor every enumerated SHA so it survives until GC with `git branch stash-rescue/${sha:0:7} <sha>`. Expect a 2-parent commit (HEAD plus index, working-tree diff only) or a 3-parent commit (HEAD plus index plus the untracked tree from a `-u` stash); the rescue branch recovers only the working-tree parent, so restore the untracked third parent separately with `git show <3rd-parent-sha> --name-only` and `git checkout <3rd-parent-sha> -- .`, committing it to the rescue branch.
5. Classify every dirty file as own, rogue, or shared, and reset rogue-owned files to the last known-good commit with `git checkout <good-sha> -- <paths>`. Never merge the rogue's overlapping edits by hand.
   - Stash verdicts: diff each rescue against the landed pin branch with `git diff --stat <pin-branch>..stash-rescue/<short>`, passing `--no-ext-diff` for stash-object diffs because an external renderer can die or render instead of diffing. Only already-landed deltas, such as later perf commits, mean the rescue is safe to delete; unique unlanded hunks mean cherry-pick it or keep the branch. After triage confirms a rescue is landed, clean it up with `git branch -d stash-rescue/<short>`. Hold `git gc`, `git prune`, and `git repack -ad` until every stash entry maps to a rescue branch or a confirmed-landed diff, and re-run the enumeration if the rescue count is below the original entry count.
6. Rebuild legitimate work deliberately from content read in-session, then verify. A `str.replace` restore script succeeds silently on a non-match. Assert the replace fired, for example `assert s.count(old) == n` before replacing, or the restored file is still the mutated one.
7. Recover orphaned commits with `git reset --hard <base>`, then `git cherry-pick <orphan>`, whose parent is the base so it reapplies exactly. Fold any formatting fix into it with `--amend`, then cherry-pick the later work back on top. Confirm the rebuilt tree with `git diff --stat <old-head> <new-head>`, which is empty for identical trees.
8. Re-verify fully, then commit immediately. Count `test result: FAILED` lines rather than only `ok` lines, because counting only ok hides a failing suite in a green-looking run. Run the CI-equivalent lint gates with `-D warnings` since local defaults are looser. An uncommitted verified state is one rogue write away from loss.
9. Fold formatting into the commit that introduced it. If a later `cargo fmt` touches files an earlier commit made dirty, fix up that commit rather than letting a style-only diff ride a semantic commit. Every commit must be fmt-green.
10. Prevent the next collision. Evidence-only workers get no write tools and an explicit contract line that a sibling is committing in this worktree. They still verify with mtimes after each wave. Workers asked to build or verify patches do it in `git archive` copies under tmp, never in the live tree. After any worker completes or fails, check the roster for resumed zombies before continuing, because they are the repeat offender.

## Traps

- Rendered view used as a patch: side-by-side text is lossy and `git apply` corrupts the tree, so quarantine with `git --no-pager diff` and verify `^diff --git` lines.
- Silent restore: `str.replace` without an assertion leaves the mutated file in place.
- Rogue edits hand-merged: overlapping rogue edits get folded in by mistake, so reset rogue-owned files instead.
- Dead-wave re-dispatch that re-sends the task text dies again: the plan, not the task, is the deliverable to carry forward.
- Stash rescue branches recover only the working-tree parent: a `-u` stash's untracked third parent needs a separate `git checkout <3rd-parent-sha> -- .`, and stash-object diffs need `--no-ext-diff`.

## Verify

`git status --short` matches only classified own and shared files, and the rebuilt tree diff against the old head is empty. A full gate run counts zero FAILED lines before the immediate commit, treating any failure in a file the wave touched as real until traced to a specific change. In `mode dead-wave`, every harvested plan item's signature grep reads landed or intentionally absent. For stash rescues, `git branch | grep stash-rescue | wc -l` equals the original stash entry count, every rescue has a landed-or-kept verdict against the pin, and no `git gc`, `git prune`, or `git repack -ad` ran before triage finished.

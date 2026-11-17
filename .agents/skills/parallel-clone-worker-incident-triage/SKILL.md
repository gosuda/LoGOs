---
name: parallel-clone-worker-incident-triage
description: "Use when parallel subagents in per-agent git clones report foreign edits, mass dirty files, or all fail at once (rate limit or session death)"
---

# Parallel clone worker incident triage

Use this skill when you run many subagents, each in its own `git clone` under a scratch directory, and one of these happens:

- A worker reports that a "foreign writer" put its changes into its clone.
- A worker's commit touches many files it never edited.
- Many workers fail at the same moment.

## Suspected foreign writer

Check formatter churn before you blame a sibling. The most common cause is the worker's own `cargo fmt --all` (or a similar fix-mode formatter) run on a base tree that is not already formatter-clean. That run rewrites dozens of files that the worker never touched, and `git add -A` then puts them into the next commit.

1. Run `git -C <clone> diff -w --stat`. If the "foreign" files disappear or shrink to whitespace-only changes, the cause is formatter churn.
2. Check whether the saved "foreign" patch has real `+`/`-` content lines. A rendered diff that shows only "No syntactic changes" (for example, difftastic output) carries no code.
3. Check the suspected sibling's own clone. If its clone is clean and the sibling reports zero edits, it is not the writer.
4. Repair: rebuild the contaminated commit with only the intended paths, then cherry-pick the later commits on top.
5. Before you stop any sibling, confirm with steps 1-3. A wrong attribution wastes the sibling's work.

Standing rules to put in every worker brief:

- Never run `cargo fmt --all` in fix mode on a base that is not formatter-clean. Format only touched files, or one package with `cargo fmt -p <crate>`.
- Stage explicit paths. Never use `git add -A`.
- Run `git status --short` and `git show --stat HEAD` before and after each commit.
- Use `git -C <absolute clone>` after a `rev-parse --show-toplevel` check, and use absolute paths in every edit.

## All workers fail together

When many workers stop together with a provider error such as `resource_exhausted` or "rate limit ... reset at HH:MM UTC":

1. This is a resource blocker, not a defect in the work. Do not redispatch at once, and do not retry unchanged.
2. Record each worker's clone, its last commit, its dirty file count, and its STATUS.md state.
3. Start one background timer that ends shortly after the reset time.
4. After the reset, resume each worker with a brief that lists:
   - the scratch path and the commits it has finished,
   - the uncommitted work that it must keep,
   - only the remaining steps.
5. Re-address the workers after a restart. Restarted agents can get new names (for example a `-2` suffix). Broadcast the new address map to every worker and integration owner.

## Session death

When the orchestrating session dies and the workers are lost:

1. For each clone, inspect STATUS.md, `git status --short`, `git log --oneline -15`, and any in-progress rebase (`git status` shows "interactive rebase in progress").
2. Dispatch one resume task for each clone. Keep finished commits, and continue an interrupted rebase instead of restarting it.
3. Verify the gates yourself before anything lands. A worker's "done" or "folded" claim is unverified until you re-run its gates.

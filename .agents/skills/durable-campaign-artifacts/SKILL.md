---
name: durable-campaign-artifacts
description: "Use when a multi-hour subagent campaign produces unlanded patches, reply drafts, queues, or kernel state, and lands them serially through a pre-commit hook: where to keep artifacts so a reboot or merged target does not destroy them, and the landing guards (git identity, format and lint ownership, shared patch stacks, host-wide test pollution)."
---

# Durable campaign artifacts

A long campaign (parallel workers building patches that a parent lands serially) lost 23 verified but unlanded fixes, all reply drafts, and all red/green evidence in one host reboot, because they lived in `/tmp` and in an eval kernel. The target PR was also merged mid-campaign, unnoticed for hours. The rebuild then hit five more avoidable faults, listed under Landing guards.

## Rules

1. Put every artifact that is not regenerable by one command under the repository, in an ignored directory (for example `.outline/<campaign>/`): worker patches and messages, intake texts, census snapshots, queues, landing scripts, reply drafts, evidence notes, downloaded CI logs. Confirm with `git check-ignore -q <dir>`.
2. Put worker worktrees under the repository too (`.outline/worktree/<Worker>`), never `/tmp/<Worker>`. A `/tmp` worktree becomes `prunable` after a reboot and its uncommitted work is gone.
3. `/tmp` holds only caches (GOCACHE, lint caches) and throwaway probes.
4. Do not keep the only copy of decisions in an eval kernel. Kernel variables die with the process. Write reply drafts, verdict maps, and evidence to a ledger file as each one is settled.
5. Land early. A verified patch that waits in a queue is at risk; a commit is not.
6. Before each landing wave and after any long wait, recheck the target: `gh pr view <N> --json state,headRefOid` and `git ls-remote <remote> refs/heads/<branch>`. A `MERGED` or `CLOSED` state, or a head the session did not push, stops landing until the user picks a new target.
7. Give parallel Go workers ONE shared `GOCACHE` (safe for concurrent writers) and private lint caches. Tell workers never to delete the shared cache: a delete during another worker's build corrupts that build.
8. Gate each hook commit on `/proc/loadavg`. Treat a timeout in a package the patch does not touch as load-class only after the same tests pass on the unmodified base on a quiet host; run that baseline and quote it.

## Landing guards

1. **Git identity first.** Before the first commit, run `git config --local user.name; git config --local user.email` and compare with `git config --global user.name`. A repo-local identity silently authors every commit. Put the check inside the landing script so it refuses to commit while a local identity exists, and print `%an <%ae>` after each commit. Repair of unpushed commits without re-running hooks or bypass flags: unset the local keys, then recreate each commit with `git commit-tree <old>^{tree} -p <new-parent> -F -` (message from `git log -1 --format=%B <old>`), assert `git diff --stat <old-tip> <new-tip>` is empty, keep the old tip under `refs/scratch/…`, and `git reset --soft <new-tip>` in the detached landing worktree. Published commits with the wrong identity are the user's decision.
2. **Someone must own format and lint.** If workers are told to skip formatters and linters, the parent must run `fmt`, `vet`, and the linter for every target OS over the COMBINED tree before the first hook commit, map each issue to the patch that introduced it (file to stem), and send it back to that owner. Otherwise the hook rejects patch after patch. Complexity limits apply to test functions too; say so in the brief.
3. **One writer per patch stack.** A shared "apply the stack through stem N, edit, save as diff against the before-tree" helper breaks when two writers run at once: a rewrite of an earlier stem while another stack is open makes the saved patch absorb foreign files. Rules: never rewrite an earlier stem while a worker has the stack open; have workers check the changed-file list against the stem's own files before each save; repair a polluted patch by rebuilding trees (`A` = stack before the stem, `Z` = after), then `patch = diff(A, A + only that stem's files from Z)`.
4. **Give late workers one fixed base.** Materialize the gated combined tree as a commit object that sits on no branch (`git commit-tree <tree> -p <tip>`, pinned under `refs/scratch/…`), and let workers diff against its HEAD. That removes stack handling for independent follow-up patches.
5. **Workers write to the wrong checkout.** Edit tools resolve relative paths against the main checkout. Demand absolute paths in every brief, and recheck `git status --porcelain` on the root before finishing.
6. **Host-wide test pollution.** A stray marker in the temp root (for example an empty `/tmp/.git`) makes every temp directory look like a repository and fails "no repository" tests in untouched packages, 5 of 5. When a hook fails in an untouched package deterministically on a tip that passed before, check the temp root for `.git` and similar markers before blaming load or the patch.
7. **Renamed agents keep old worktrees.** A respawned or revived worker gets a `-2` suffix. Send each one its exact worktree path instead of `<YourName>`.
8. **Do not accept an evidence-free review.** A `pass` with zero findings and no reasoning is not a result. Ask the reviewer to trace the three riskiest new paths with file and line, and to record each trace as a finding.

## Recovery after a loss

1. Bind the target again (state, head, merge commit) and report what is merged, what is lost, and what was never posted.
2. Check that the root checkout and the stash list hold no surviving copy (`git stash list`, `git worktree list`, `git worktree prune`).
3. Rerun the census into the durable directory; rebuild the intake file from it.
4. Rebuild fixes from the review texts, partitioned by file ownership so no two workers edit one file.
5. Re-prove red and green for every rebuilt fix; old evidence does not transfer.
6. After a reboot that left worktrees intact, respawn one worker per worktree with a resume brief: read `git status` and `git diff HEAD` (staged and unstaged), keep sound work, finish the rest.

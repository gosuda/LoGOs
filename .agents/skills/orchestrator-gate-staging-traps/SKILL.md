---
name: orchestrator-gate-staging-traps
description: "Use when an orchestrator gates subagent slices on a shared host: ENOSPC with free bytes, flaky \"file does not exist\" gate failures, or a live tree broken by in-flight workers."
---

# Orchestrator gate staging traps

Use this when you verify worker slices yourself while other workers still write to the same checkout.

## ENOSPC while `df -h` shows free space

1. Run `df -i /tmp`. A tmpfs has an inode limit; 100% inodes gives "No space left on device" with bytes free.
2. Look at the `rip` graveyard (`/tmp/graveyard-<user>/tmp/`). `rip -f` on build caches (Go caches, cargo target and build dirs, `.lake`, scratch exports) moves them there, so the inodes stay used.
3. Free them with plain `rm -rf` on the buried cache directories only. Leave graveyard entries that are not regenerable.
4. Tell workers: remove own build caches and scratch build trees under `/tmp` with `rm -rf <exact path>`; keep `rip -f` for everything else. Put that rule in the shared worker contract.
5. A hook or recipe that exports the whole index per commit multiplies the problem. Export only the files the check reads, and delete the export with `rm -rf`.

## Gate runs that fail on files that exist

- Tool calls in one response block can run concurrently. An export or `rm -rf` of a staging directory in the same block as the gate that reads it races. Symptoms: "failed to resolve mod", "Could not locate working directory", a format diff that disappears on rerun.
- Put the export and the gate in one command, or in separate turns. The same holds for an edit followed by a test of that edit.

## Live tree broken by in-flight workers

- Do not run whole-tree gates on the live checkout while workers copy files back. Build a clean export (`git archive HEAD | tar -x -C <dir>`), overlay only the slice under test, and gate there.
- Keep a refreshed clean export and a built binary at a fixed path for workers that need an oracle, and announce the commit it was built from after each refresh.
- A change that compiles only after the parent regenerates tables must not be copied back piecemeal. Workers leave dependent code in a handoff directory and copy back only the data and generator files.
- Untracked packages left by dead workers break whole-tree `gofmt`, vet, and lint. Park them under an ignored dot directory until a takeover slice owns them.
- When you commit a gated version while a worker keeps editing the same file, stage the gated bytes directly: `git hash-object -w <staged copy>` then `git update-index --add --cacheinfo 100644,<hash>,<path>`.

## Decisions and timeouts

- An `ask` form that times out submits its preselected value. That is not user consent. Preselect the option that follows the approved plan, state your own recommendation in the form text, and raise the question again in the next report.
- After a worker report says a count is zero, rerun the count yourself on HEAD before you state it. A count taken on a working tree with other workers' uncommitted fixes is not the count at HEAD; say which tree it was.

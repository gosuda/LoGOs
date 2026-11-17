---
name: share-one-build-slot-across-subagents
description: "Use when the host is shared or overloaded and many subagents must build or test: one flock-guarded build slot, load-owner check before blaming your own workers, edit-only fan-out, and prepared git facts for scouts that have no git."
---

# Share one build slot across subagents

Use this when a build-heavy campaign runs on a host that other sessions also load, or after an overload or restart.

## 1. Find who owns the load before you act

- Read `/proc/loadavg`. The fourth field is `runnable/total scheduling entities`, not a thread count of your work.
- List top CPU users: `ps -eo pcpu=,nlwp=,etimes=,comm=,args= --sort=-pcpu | head`.
- Count your own builds: `pgrep -c -x cargo` (or the build tool in use). Zero means the load is not yours.
- Do not write a cause in the ledger until one of these commands shows it. Never kill a process you did not start.

## 2. Ask the owner for one number

Ask for a load limit and a build-slot count in one question. A limit below the host's steady load from other sessions blocks every build; say so with the measured load.

## 3. One lock for every build call

- Create one lock file inside the repo's scratch area, for example `.outline/gates/cargo.lock`.
- Every worker wraps every build call: `flock <lock> env ... CARGO_BUILD_JOBS=<n> cargo ...`.
- Take the lock per call, not per script. Read the load after the lock is held; if it is over the limit, release, wait, retry a bounded number of times, then return state.
- Give each worker its own target directory. Never run a build in the background beside another.
- Check the lock works: `ps -eo pid=,etimes=,args= | grep '[f]lock '` must show one holder and the rest waiting.

## 4. Split work into edit-only and verify

- Fan out edits to many workers that may not compile: read and edit only, save `git diff --binary` to a file, no commit.
- Queue a small number of verify workers on the lock: apply one diff, compile, show each test red at an assertion then green, commit, `git format-patch`.
- Treat every edit-only result as unverified in reports until its verify step returns.
- Review points to hand the verifier: any behaviour change the editor mentions in passing, any "left to fail" configuration, any on-disk layout change (needs a format-marker decision from the repo's policy, not from the worker).

## 5. Keep state on disk

- Clones live under the repo's ignored scratch folder on disk, never on tmpfs (`/dev/shm`, `/tmp`); a restart wipes tmpfs.
- After each integration step, save the tip into the main repo: `git fetch <clone> +HEAD:refs/wip/<name>`.
- Long loops write one result line per step to a file and resume from it.

## 6. Read-only scouts may have no git

- Export facts once: commit lists per range, `diff -M --stat` and `--name-status`, each commit as a patch file, and a second clone checked out at the base commit.
- Send each scout the paths. Path-filtered `git diff -M` over many renamed files is slow; export lists, not per-file diffs.
- For large audits, shard a computed file list (for example changed test files by added lines) and require the return to start with `files in shard: N, files audited: N`. Reject a partial sweep; re-dispatch it as shards.

## 7. Reduce your own checks openly

If one build slot makes a per-commit check too slow, cut it only where another oracle covers it (for example a pinned tree hash plus "each original commit already passed"), record the cut and its reason in the ledger, and tell the owner.

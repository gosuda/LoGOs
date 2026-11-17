---
name: clean-job-leftovers
description: "Use when an orchestrated job or subagent finishes: remove its clones, target dirs, scratch, and caches without losing unique work, live state, or inputs that remaining checks still read."
---

# Clean job leftovers

Remove what a finished job left behind. Keep only what holds unique work or live state.

## Before removing anything
1. Confirm the job is finished: its task result was delivered, or `read proc://` shows it idle. Never remove a tree a running worker uses (check `/proc/*/fd` and recent mtime for caches).
2. Classify each path:
   - Regenerable: `target/`, `build/`, `CACHEDIR.TAG` dirs, `/tmp/cargo_cache/<lane>`, Go build caches, binaries built from a known commit, run datadirs whose inputs are kept. Use `rm -rf --`.
   - Git repos and clones: check for unique commits with `git -C <repo> rev-list --all | git -C <main> cat-file --batch-check` and count `missing`. If any are missing, or refs matter, `git bundle create <archive>/<name>.bundle --all` and `git bundle verify` before removal.
   - Dirty trees: save `git diff --no-ext-diff --binary HEAD` first. On a `--no-checkout` clone, `git diff HEAD` lists the whole tree as deleted: run `git reset -q` or skip; it is not a probe.
   - Registered worktrees: `git worktree remove --force <path>` from the owning repo. A worktree with pushed, clean HEAD and only build outputs among its ignored files loses nothing. Check with `git status --porcelain --ignored` and compare HEAD with the remote ref first.
   - Small notes and logs (< 2 MB, outside repo/target/build): tar them into `.outline/archive/<name>-notes.tar`.
   - Small untracked files outside git: `rip -f` (small files only; see the graveyard note below).
3. Never touch: running service datadirs (for example `.outline/mainnet-72`), service binaries (for example `.outline/drafts/b6-base`), shared reference corpora, the main checkout's tracked files, and paths whose origin you cannot show. Ask the user before removing irreplaceable data even when the job is done.

## Inputs of remaining checks
Before removal, list every path that a remaining verification step reads: probe inputs, repro programs, corpus checkouts, gate worktrees, configs, the head binary. Get the list by running each helper once or by reading its source. String constants of a helper do not show paths that it builds at run time; one cleanup removed a repro directory on that guess and the final check failed. Keep those paths until the last evidence run is done. A path removed with `rm -rf` does not come back, and a third-party checkout costs a network fetch, so a later run can cover less than the earlier one.

## Persistent shell options
A persistent shell keeps `set -e` from an earlier call. A cleanup batch then stops at the first command that exits nonzero and removes nothing. A probe placed first does this: `pgrep ... | grep -vc pgrep` exits 1 when the count is 0, which is the good case. One cleanup printed `0`, exited 1, and left 7.6G in place while the todo was marked done in the same turn. Start the batch with `set +e`, put probes in their own call or end them with `|| true`, and mark the cleanup done only after the `ls` output shows the paths gone.

## rip and TMPDIR
`rip` puts its graveyard in `$TMPDIR/graveyard-$USER`. A shell or eval kernel with a redirected `TMPDIR` buries files there, not in `/tmp/graveyard-$USER`, and `rip -s` from another shell does not list them. Check `echo $TMPDIR` in the process that ran `rip`. Restore with the same variable: `TMPDIR=<that dir> rip -u <graveyard>/<absolute original path>`. A graveyard inside a cache directory dies with that cache, so remove that cache last and on purpose. A `**` glob skips hidden directories such as `.outline`: test the full path instead.

A persistent shell keeps a redirected `TMPDIR` after you remove the directory that it names. The next `rip` in that shell creates the directory again, with a graveyard in it. After the cache is removed, run `rip` with `TMPDIR=/tmp` or reset the variable, and make `ls` on the parent of the cache the last step of the cleanup.

## /tmp quota
`/tmp` can have a per-user quota. Symptoms: `disk quota exceeded` from `go build` under `$WORK`, and `go tool not available: write /tmp/testenv-...` from `analysistest`. Set `GOCACHE`, `GOTMPDIR`, and `TMPDIR` to a directory outside `/tmp` for builds and tests, give the same three variables to every worker, and remove that directory when the work ends. Burying scratch with `rip` into a `/tmp` graveyard frees nothing on `/tmp`.

## Cargo cache lanes
Map a lane to its project by `ls <lane>/debug/.fingerprint | grep -c '^bitcoin-rs'`. Remove only lanes of this project with no open fds and no change in the last hour.

## After removing
Run `ls` and `df -h` on each touched filesystem and quote the result. When `df` hangs, use `timeout 30 df -h <path>` and `du -sh` per path. Tell the user what is kept and why: unpushed commits, records, and paths you did not create.

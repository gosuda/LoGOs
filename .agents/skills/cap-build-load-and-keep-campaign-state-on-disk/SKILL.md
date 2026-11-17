---
name: cap-build-load-and-keep-campaign-state-on-disk
description: "Use before fanning out many building subagents (cargo, Kani, test suites) in per-agent clones, or when resuming after a host restart wiped tmpfs: cap concurrent builds and keep clones, refs and red evidence on durable disk."
---

# Cap build load and keep campaign state on disk

A fan-out of 14 building workers (one cargo target dir each, default `-j`) drove an 80-core host to load 68,147 with 632,033 threads. The host was restarted. Everything in `/dev/shm` was lost: the integration tree, a rebuilt branch, the base clone that the saved bundles depended on, and 11 workers' unfinished work.

## Before dispatch

- Count building workers, not workers. Read-only mappers and scouts cost nothing; each cargo, Kani or test-suite worker costs a full build.
- Cap: at most 3 building workers at once. Each runs ONE cargo process at a time, with `CARGO_BUILD_JOBS=12..16` and `-- --test-threads=8`. Put the cap in every brief as a hard rule, and say "never run cargo in the background beside another".
- Tell each worker to read `/proc/loadavg` before a cargo call and wait when it is far above the core count. Other tenants also load the host, so set the threshold above their baseline.
- Queue the remaining lanes. Dispatch the next lane when a slot frees. Do not start a wave "to keep busy".
- Workers build only the named test filters of the crates they touch. The parent runs fmt, clippy and workspace suites once per phase.

## Durability

- Put clones under the repo's durable scratch (for example `.outline/worktree/<name>/repo`), not `/dev/shm`. tmpfs is wiped on restart.
- After each integration step, save the tip into the main repo: `git fetch <clone> +HEAD:refs/wip/<name>`. A ref in the main repo survives; a clone in tmpfs does not.
- A bundle made with a prerequisite (`base..HEAD`) is useless when the base commit lived only in a wiped clone. Keep `git format-patch` files as the durable form, and also give the base commit a ref in the main repo.
- Save fault-plant patches and their exact test commands on disk the moment a worker reports them. Red evidence that lives only in a worker clone is gone after a restart, and every "fixed, pending replay" item then needs a new plant.
- Keep the replay harness on disk beside the faults, not in tmpfs.

## Signs of trouble

- A worker reports builds hitting their deadline, or a load average in the thousands.
- `ps`, `procs` or `df` take a minute or time out.
- A supervised service exits without an exit code.

When any of these appear: stop starting builds, tell workers to stop their own jobs (never `pkill`), and save the integration tip to a ref before anything else.

## After a restart

1. Check `uptime -s`, then `ls /dev/shm`. Process ages of a few minutes mean a restart, not a slow host.
2. List what survived: main repo refs, saved patches, registers, archives.
3. Rebuild the integration series from the saved patches with git only (`git am -3`), on a temporary base if the real base must be rebuilt by a worker. No build is needed for this step.
4. Refold any small fixups (tag lines, doc names) into their owning commits: split the tip diff into `-U0` hunks, `git apply --cached --unidiff-zero` each, `git commit --fixup=<owner>`, then `GIT_SEQUENCE_EDITOR=: git rebase -i --autosquash <base>`. Find the owner with `git log -S'fn <test_name>(' --reverse`.
5. Redispatch lost lanes under the cap, with full briefs: the workers' context is gone too.
6. Tell the user plainly what was lost and what survived.

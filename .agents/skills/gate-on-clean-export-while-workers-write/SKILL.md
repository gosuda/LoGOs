---
name: gate-on-clean-export-while-workers-write
description: "Use when an orchestrator must gate and commit slices while subagents still edit the same live tree, or when /tmp reports ENOSPC with free bytes."
---

# Gate on a clean export while workers write

Use this when you verify and commit subagent slices and other subagents still edit the same checkout.

## Rules

1. **Never gate on the live tree while a worker edits it.** A half-written file from another worker fails or passes the gate for the wrong reason.
   - Build a stage: `git ls-files -z -- <paths> | git checkout-index -z --stdin --prefix=/tmp/stage/`, then copy only the finished slice's files on top.
   - Run fmt, lint, and tests in the stage.
2. **Commit the bytes you gated, not the working file.** If a worker may have touched the file since you copied it, stage the gated copy:
   `h=$(git hash-object -w /tmp/stage/<path>); git update-index --add --cacheinfo 100644,$h,<path>`.
3. **Put export and gate in one command.** Tool calls in one parallel batch can run at the same time. An export in one call and a gate in the next call of the same batch race, and the gate reads a half-written tree. Symptom: `file does not exist` or `could not locate working directory` on a path that exists a moment later.
4. **Give workers a clean reference.** Keep `git archive HEAD` in a fixed read-only directory and a binary built from it. Refresh both after each commit that changes behaviour, and tell the workers the commit id. Swap the directory with `mv`, not delete-then-create.
5. **A schema change that needs regeneration must not land piecemeal.** A worker that adds a field to a data row schema copies back only the data and generator files. The dependent code stays in a handoff directory until the parent regenerates. Otherwise the live tree does not compile for everyone.
6. **Run done-when gates on an export of HEAD.** Untracked work-in-progress packages from dead workers break whole-tree lint and format checks. Park them outside the module's package tree (a dot directory is invisible to `go list ./...`).

## /tmp says ENOSPC but `df -h` shows free space

- Check inodes: `df -i /tmp`. A tmpfs has a fixed inode count.
- `rip -f` moves files to a graveyard under `/tmp`, so buried build caches keep their inodes. Remove regenerable caches (Go build cache, cargo target, `.lake`) with plain `rm -rf <exact path>`; keep `rip` for files that are not regenerable.
- A pre-commit hook that exports the whole index to `/tmp` on every commit multiplies the problem. Export only the file types the hook checks, and delete the export with `rm -rf`.

## Asking the user mid-run

- A form that times out submits its preselected value. That is not consent. Preselect the option that follows the approved plan, state your own recommendation in the text, and report afterwards that the answer was a timeout.

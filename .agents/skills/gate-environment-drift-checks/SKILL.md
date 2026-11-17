---
name: gate-environment-drift-checks
description: "Use when a long multi-agent campaign runs verification gates on a shared host: a gate fails every leg at once, tool-gated tests may be skipping, a disk fills, or a worktree is reused by a new lane."
---

# Gate environment drift checks

A long campaign's gate can go red, or stay falsely green, for reasons that are not in the code. Check these before reading a gate result as a product signal.

## 1. Every leg fails within seconds: suspect the toolchain path

- Read the build leg's log first. A fallback line such as `<path> does not exist, found /usr/bin/go` means the bootstrap toolchain moved.
- A package manager (Homebrew, apt) can replace a versioned directory mid-campaign. `ls` the parent directory and compare its mtime with the last green gate.
- Fix: download the exact toolchain version to a directory you control (for example `<repo>/.outline/upstream-go<version>`), verify its checksum against the vendor's published list, and point the gate script, the lane brief, and gofmt at it.
- Then `grep -rn` the tracked tree for the old host path. Tests that hard-code it now fail or skip. Replace the literal with an environment variable the test harness passes through, and set that variable in the gate script.
- Tell every live lane the new paths. Lanes rebuilt from an already built tree keep working, so they will not notice until gofmt or an oracle leg runs.

## 2. A green gate may have skipped legs

- A gate that runs with `env -i PATH=<tree>/bin:/usr/bin:/bin` hides every test gated on a tool outside that PATH (qemu user emulators, a language server, a newer node).
- List the gates once: `grep -lE '\[!?exec:|LookPath\(' <test dirs>`. For each tool, either add its directory to the gate PATH or record the leg as not run.
- Run each tool-gated test alone with `-v` and confirm no `skip` or `stop` fired. Expect real failures the first time: assertions written while a leg was skipped were never observed.

## 3. A stale binary gives false results in both directions

- A lane or auditor that rebases without rebuilding tests old code. A "pre-existing failure" claim made after `git checkout <base> -- <files>` with no rebuild proves nothing.
- Before trusting a reproduction or a refutation, compare the binary mtime with the newest commit that touches the compiler.
- Put "rebuild after every rebase and every product edit" in each brief, and name the wider test set that a narrow rerun misses (for example: a change to generated identifiers must also run the output round-trip tests).

## 4. Reusing a worktree

- An agent that reported "complete" can be revived by a queued message and keep editing its old worktree.
- Before assigning a worktree to a new lane, kill the previous agent (`proc://<id>/kill`), or give the new lane a different worktree.
- If a lane reports edits it did not make, find the other writer first. Do not tell the lane to restore the file until you know whose change it is.

## 5. Read-only auditors with a shell

- State "never edit any file in any worktree" and give a scratch directory for probes.
- Watch status lines for words such as "revert pending". Ask the agent which path it touched, have it restore the path, and check `git status --porcelain` of the shared tree yourself.
- Auditors with no shell sometimes write the report to a mistyped directory. If a promised file is missing, `find` it by name under the sessions root, copy it into place, and remove the stray copy.

## 6. Disk

- Lanes reporting "no space" stall silently. Check `df -h` on the home filesystem and the scratch tmpfs when two lanes mention space.
- Per-gate and per-lane build caches are regenerable: remove the caches of finished gates and of lanes whose worktrees are idle. Keep the caches of active lanes.
- Tell the stalled lanes to rerun the failed build once space is back.

## 7. Landing a fix out of a slow lane

- When a lane has one verified commit that unblocks the gate and many unrelated rows still open, cherry-pick that commit onto the landing branch. The lane's later rebase drops it as already applied.

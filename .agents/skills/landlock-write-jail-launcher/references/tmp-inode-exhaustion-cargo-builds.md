---
name: tmp-inode-exhaustion-cargo-builds
description: "Use when cargo, rustc, sort, or tests fail with \"No space left on device\" or \"cannot create temporary file\" while disk bytes are free: /tmp tmpfs is out of inodes."
---

# /tmp inode exhaustion during builds

## Symptom

- Builds fail with `No space left on device` when rustc creates incremental dirs, or `sort` reports `cannot create temporary file`.
- `df -h` still shows plenty of free space. `df -i /tmp` shows 100% IUse. The usual cause is a tmpfs /tmp with a fixed inode cap, about 1M.

## Diagnose first

1. `df -i /tmp` confirms the inodes are gone.
2. Rank the top-level entries by inode count:
   `for d in /tmp/*/ /tmp/.[!.]*/; do printf '%s %s\n' "$(find "$d" -xdev 2>/dev/null | wc -l)" "$d"; done | sort -rn | head -15`
3. For each large entry, get the owner and mtime with `ls -ld --time-style=+%m-%d_%H:%M <dir>`. Check that no process uses it: `procs --json | jaq -r '.[] | .Command // ""' | rg -c '/tmp/<pattern>'`. A cache that a running process uses, such as a shared `cargo_cache`, is live. Never touch it.

## Unblock without deleting (do this first)

- Point every build at a gitignored temp dir on the big filesystem: `mkdir -p <workspace>/target/tmp`, then prefix every cargo, rustc, sort, and test command with `TMPDIR=<workspace>/target/tmp`. Add `RUSTC_WRAPPER=` if sccache also breaks.
- The environment resets on each bash call. Every agent must export it on every command, not once.
- Prove the fix with one real build before telling other agents to rely on it.

## Cleanup needs the user's consent

- Deleting other sessions' dirs can't be undone. Ask first.
- A timed-out or auto-selected answer is NOT consent. Treat it as no answer and take the reversible path instead.
- The reversible path is to bury the dirs with `rip -f --graveyard <dir on /home>`. Pick only dirs owned by the current user, at least 2 days old, with no live process (`find /tmp -maxdepth 1 -type d -user $USER -name '<pattern>' -mtime +1`). Keep the graveyard out of `target/`, because `cargo clean` would silently destroy it. A gitignored private dir works.
- If the user later asks for permanent deletion, `rm -rf` the graveyard dir and confirm with `test ! -e`.
- Check `df -i /tmp` again afterwards and tell the agents it's clear, but keep the TMPDIR prefix in place.

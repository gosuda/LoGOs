---
name: memory-dir-tracked-path-guard
description: 'Use when a memory skill must refuse a `MEMORY_DIR` that git would track without blocking the gitignored default under `~/.claude/projects/`. Put the check in `resolve-paths.sh`, not the `SKILL.md` recipe.'
---

# Guard a memory directory against git tracking

The default memory dir is `~/.claude/projects/<encoded>/memory`. That `projects/` is gitignored, so a naive `git rev-parse --is-inside-work-tree` test would block the default.

## Contract

| Field | Bound contract |
|---|---|
| Trigger | `memory-update` or `memory-clean` must refuse a path git would commit while the default still resolves. |
| Authority | Local edits to the two `resolve-paths.sh` copies and the matching Authority and failure sentences. |
| Side effect | Resolver exits 1 on a tracked path. The gitignored default still passes. |
| Done | The default under `projects/` passes. `/tmp` passes. A missing or existing directory inside a work tree is refused. |

## Procedure

1. Walk to the nearest existing ancestor so a missing in-repo override cannot skip the git check.
2. Maintain both resolver copies in lockstep:
   - `plugins/odin-knowledge/skills/memory-update/scripts/resolve-paths.sh`
   - `plugins/odin-knowledge/skills/memory-clean/scripts/resolve-paths.sh`
3. Insert the check after `_validate_memory_dir` on both the override and the encoded default:
   ```bash
   git -C "$probe" rev-parse --is-inside-work-tree >/dev/null 2>&1 || return 0
   root="$(git -C "$probe" rev-parse --show-toplevel)"
   git -C "$root" check-ignore -q "$d" && return 0
   printf 'ERROR: memory dir is tracked by git: %s\n' "$d" >&2
   exit 1
   ```
   SKILL.md states the property. The shell recipe lives in `resolve-paths.sh`. Mirror the Authority and failure class on both skills.

## Traps

- `git -C "$MEMORY_DIR" rev-parse --is-inside-work-tree` is true for every default run and would block 100% of them.
- `git check-ignore` from the current repo treats an outside path as not ignored and would also block the default.
- `toplevel == MEMORY_DIR` almost never fires because memory is a subdirectory.

## Verify

| Path | Result |
|---|---|
| Existing `~/.claude/projects/.../memory` | pass |
| `/tmp` | pass |
| Missing dir inside this work tree | refuse |
| Existing tracked dir (`docs/`) | refuse |

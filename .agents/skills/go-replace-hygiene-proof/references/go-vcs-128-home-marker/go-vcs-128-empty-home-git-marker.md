---
name: go-vcs-128-empty-home-git-marker
description: "Use when Go builds or test suites fail with \"error obtaining VCS status: exit status 128\" on this host because /home/alpha/.git is an empty directory marker"
---

# Go VCS status 128 from an empty home `.git` marker

## Symptom

Go builds/tests fail with:

```
error obtaining VCS status: exit status 128
	Use -buildvcs=false to disable VCS stamping.
```

across many packages at once, while the real repository checkout is healthy.

## Diagnosis (run once, read-only)

1. `git -C /home/alpha status --porcelain` exits 128, "not a git repository".
2. `/home/alpha/.git` exists but is an **empty directory**: Go's repo discovery
   finds the marker, then `git` rejects it because a `.git` dir with no
   `HEAD`/objects is not a valid repository.
3. Test frameworks that create throwaway modules under `$HOME` (cmd/go script
   tests, `go run` scratch dirs) hit this; module creation under a clean
   `TMPDIR` does not, because discovery stops at the filesystem boundary
   before reaching `$HOME`.

Confirm no `GIT_DIR`/`GIT_WORK_TREE`/`GIT_CEILING_DIRECTORIES` overrides are
set before blaming the marker.

## Fix that preserves the gate contract

Point `TMPDIR` and `GOTMPDIR` at a clean writable scratch directory (for this
host: `mktemp -d /tmp/logos-native-<task>-XXXX`), keep `GOENV=off
GOTOOLCHAIN=local`, and rerun the **same command unchanged**. VCS stamping
stays enabled, so the run is still valid acceptance evidence.

Check scratch capacity first when the gate is large (`stat -f /tmp`; the full
`run.bash` suite needs ~1 GB and tens of thousands of inodes; `df` can hang on
this host, prefer `stat -f`).

Never green a gate with `-buildvcs=false`: that hides the broken checkout and
violates the gate contract. Recording the failure with the workaround applied
is the honest outcome.

## Quarantine of the marker

Removing `/home/alpha/.git` needs explicit user approval and only if it is
still empty. `rip -f /home/alpha/.git` can fail under sandboxed sessions:
rename across devices (`EXDEV` to `/tmp` graveyard) is handled by copy, but
the final `unlinkat(..., AT_REMOVEDIR)` on the original can fail `EACCES`.
When that happens `rip` cleans up its temporary copy and leaves the marker in
place; do not change permissions or ownership to force it. Record the strace
and ask the user to run the quarantine from a process with normal write access
to `$HOME`.

## Evidence pattern

Capture per attempt: the exact argv, environment (especially `TMPDIR`,
`GOTMPDIR`, `GOENV`, `GOTOOLCHAIN`), exit code, and stdout/stderr. One
clean-scratch rerun of a previously failing VCS-occluded test (it should pass)
proves the attribution before you launch the full gate.

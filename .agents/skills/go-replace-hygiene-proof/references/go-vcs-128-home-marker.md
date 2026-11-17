---
name: go-vcs-128-home-marker
description: "Diagnosing and resolving Go build or test failures with VCS status exit 128 caused by empty git markers or repository roots in HOME; scopes GIT_* environment probes and toolchain settings."
---

# Go VCS exit 128 from an invalid home .git marker

Symptom: many gate failures like `error obtaining VCS status: exit status 128` plus
`Use -buildvcs=false to disable VCS stamping.`, often mass-duplicated across cmd/go
script tests, wasm builds, and any test that creates a temporary module.

## Diagnosis (verified 2026-10-22 on this host)

1. Find the directory the failing build used. Script tests print `cd <dir>` lines;
   the observed case was `cd /home/alpha` from test temp modules inheriting HOME.
2. Run `git -C <dir> status --porcelain`. Observed: exit 128, "not a git repository".
3. Read `<dir>/.git`. Observed: an EMPTY directory. Go's buildvcs sees the marker and
   shells out to git; git rejects an empty .git dir, so every stamped build fails.
4. Confirm no env override is at fault: check GIT_DIR, GIT_WORK_TREE, GIT_INDEX_FILE,
   GIT_COMMON_DIR, GIT_CONFIG_SYSTEM, GIT_CONFIG_GLOBAL, GIT_CEILING_DIRECTORIES,
   GIT_CONFIG_NOSYSTEM. All were unset in the verified case.

## Workaround that keeps VCS stamping enabled

Do NOT add `-buildvcs=false` and do NOT edit expectations. Point TMPDIR and GOTMPDIR
at a fresh clean scratch directory (outside HOME and outside any repo, e.g.
`mktemp -d -p /tmp`), so temporary modules never inherit the broken marker:

    export TMPDIR=$(mktemp -d -p /tmp) GOTMPDIR=$TMPDIR
    # rerun the identical gate; stamping stays on

Verified: a previously failing cmd/go script test passed with only this change, and a
full `./run.bash --no-rebuild` milestone gate went from ~15 failed packages (nearly all
VCS 128) to only the genuinely failing tests.

## Quarantining the marker needs real write access

With user approval, the empty `<dir>/.git` can be quarantined with `rip -f <dir>/.git`
(recoverable via `rip -u`). From the agent harness shell this FAILED twice:

- `rename(...)` returned EXDEV (graveyard is on another filesystem), then
- `unlinkat(<dir>/.git, AT_REMOVEDIR)` returned EACCES (write jail).

rip cleaned up its temporary copy; the marker stayed untouched. Record the failure and
ask the user to run the one-line quarantine from a normal shell; never chmod, never
sudo, never disable stamping as a substitute.

## Honesty rules

- Recheck the directory is still empty immediately before any quarantine.
- After a workaround run, attribute remaining failures on their real causes; the VCS
  family is resolved, not waived.
- Keep evidence: strace the failed quarantine (`strace -f -e trace=%file rip -f ...`)
  and save the trace next to the gate output.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `go-vcs-128-empty-home-git-marker` | Use when Go builds or test suites fail with \"error obtaining VCS status: exit status 1... | [go-vcs-128-empty-home-git-marker.md](references/go-vcs-128-empty-home-git-marker.md) |


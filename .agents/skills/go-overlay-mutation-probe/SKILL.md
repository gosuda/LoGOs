---
name: go-overlay-mutation-probe
description: "Use to prove Go tests catch a fault, or red/green a fix against old code, without editing repo files, via go test -overlay."
---

# Go overlay mutation probe

Prove a Go test detects a fault (or that a new test is red on the pre-fix code) without touching the working tree. `go test -overlay` swaps one source file for a scratch copy at build time.

## Procedure

1. Make the variant file in scratch space (never in the repo):
   - Old code: `git show HEAD:<path> > /tmp/work/mut/old_<name>.go` (or `<rev>:<path>`).
   - Mutant: copy the file and replace one exact snippet. Assert the snippet exists; a missing pattern is a probe error, not a survivor.
2. Write the overlay JSON with absolute paths:
   `printf '{"Replace":{"%s":"%s"}}' "$PWD/<path>" /tmp/work/mut/<name>.go > /tmp/work/mut/<name>.json`
   - To delete a file in the overlay (e.g. a new helper the old code lacks), map it to `""`.
3. Run only the relevant test:
   - Same package: `go test -count=1 -overlay <json> -run '<TestName>' ./<pkg>`
   - Test in another package that builds a binary (e2e): `GOFLAGS="-overlay=<json>" go test -count=1 -run '<TestName>' ./<pkg>` so the child `go build` also sees the overlay.
4. Classify from the log, not the exit code alone:
   - `--- FAIL: <Test>` = killed (good).
   - `[build failed]` = the mutant does not compile; rewrite it so it compiles (e.g. `len(x) < 0 ||` instead of deleting a used variable). A build failure proves nothing.
   - pass = SURVIVED: sharpen the test before touching more code.

## Pitfalls

- Use a loop script that prints one line per probe (`name: killed (<first FAIL line>)` / `SURVIVED` / `PATTERN-MISSING`); use `printf '%s\n'`, not `echo`.
- Keep `-count=1` so cached passes do not hide the mutant.
- One mutation per probe; one probe per distinct plausible fault (bound off by one, inverted condition, dropped filter, wrong precedence, silent error).
- Red evidence on old code is only valid when the old file still compiles against the new tests; if the new test references new symbols, mutate behavior inside the new code instead.

---
name: test-purge-gate-and-replay-hygiene
description: Use when a wave of workers adds or removes Go test assertions and the lead agent must prove novelty with fault replays and clear every repo gate before committing.
---

# Test-purge gate and replay hygiene

## Gate completeness before any "green" claim
- Run the repo's real gate (`just verify` or its recipes), not a subset. Adding assertions to existing tests pushes functions over the repo's complexity limits (for example cyclop 9, gocognit 14) and into govet shadow, revive nesting, wastedassign and dupl findings. A race-enabled test run alone does not catch them.
- Run `golangci-lint run --max-issues-per-linter 0 --max-same-issues 0 ./...` on the live tree AND on the pristine HEAD export. Zero issues at HEAD means every finding belongs to the pending edits.
- Lint repair rule for workers: extract named assertion helpers called on every original path, table-drive repeats, rename shadowed variables. Never delete a case, loosen an exact comparison, or change a deadline. Re-replay the recorded faults afterwards and require every previously failing fault to still fail.
- Keep a second linter (for example gglint, sloplint) in the loop. Attribute its findings by diffing against the same run on HEAD with line numbers stripped.

## Fault replay (novelty proof) hygiene
- A hunk stays only if the WHOLE pristine HEAD package suite passes under some realistic fault and the final suite fails through that hunk.
- Replay with an overlay on a private export, never by editing the repo. Record `rc` and failed test names per fault.
- Contamination check: if several unrelated faults are "caught by HEAD" through the same single test name, rerun them on a quiet host. A test that builds thousands of files fails on inode exhaustion of `/tmp`, which fakes a HEAD catch and wrongly restores a valid hunk.
- Do not run workers or replays with 3 or more parallel Go builds while `/tmp` is near full. Check `df -i /tmp` first.
- Keep a backup copy of every test file before a restore pass. A restore pass without a backup cannot be undone except from worker transcripts.
- Result sets of heavy faults (many tests failing) vary run to run. Compare `rc` and the failed names of low-count faults only.

## Environment traps
- Never point GOTMPDIR or TMPDIR under `$HOME`. Tests that sandbox or confine reads fail when the test binary lives under the home directory, even on pristine HEAD. Run gates with both variables unset and a warm GOCACHE.
- Do not `rm -rf /tmp/go-build*` blindly on a shared host. Cross-OS `go vet` (GOOS=darwin) can create hundreds of build trees in `/tmp`; clean only your own.

## Elicitation
- A question form that times out and returns defaults is not an answer. Keep those decisions open and do not commit, publish or restore on them.

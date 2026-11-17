---
name: replay-worker-fault-evidence
description: Use when subagents in scratch clones report red-before/green-after test evidence and the parent must replay it on the integration tree before accepting the fix
---

# Replay worker fault evidence

A worker's "red then green" counts only after the parent replays it. This procedure makes the replay mechanical.

## Worker contract (put it in every fix brief)
- Plant the fault in the worker clone, run the test, and quote the failing line.
- Before reverting, save the fault with `git -C <clone> diff --no-ext-diff --binary --output=<dir>/<id>.patch`.
- Save the exact test command in `<dir>/<id>.cmd`.
- Revert with `git -C <clone> checkout HEAD -- <file>`. Then `git status --short` must be empty.
- If no realistic fault turns the test red, delete that test case. A test that never failed proves nothing.

## Parent replay
1. Make one replay clone at the integration tip, with a private `CARGO_TARGET_DIR` and `CARGO_BUILD_BUILD_DIR`. Never share a build dir across clones with the same relative paths: stale artifacts satisfy the build.
2. Replay each `<id>.patch` and `<id>.cmd` pair:
   - apply the patch with `git apply --3way`;
   - run the command (drop `--manifest-path` if present, add `--locked`) and record the rc and the failing lines;
   - restore with `git checkout HEAD -- .` and `git reset -q`, and check the tree is clean;
   - run the command again and expect green.
3. Fault types:
   - Worker gave only a description: use an inline fault (exact-string replace). Require the pattern to occur exactly once.
   - Fix commit with a new test: the red comes from reverting that commit's production files with `git show <commit> -- <files> | git apply -R`.
4. Log one JSON line per case. Run the script in the background with no deadline, then read the JSON log. Do not poll.
5. A test that passes under its fault is masked: send it back or delete the case.
6. A timing-sensitive red under host load is inherited only if a rerun on the base tree shows the same failure.

## Dispatch hygiene seen with scratch-clone workers
- After dispatch, check every clone's base: `git -C <clone> log -1 --format=%h` must equal the brief's base. One worker cloned the default HEAD instead.
- Workers that use relative paths can edit the main checkout. Save that diff (`git diff --no-ext-diff --binary -- <paths>`), then `git checkout -- <paths>`. Require absolute paths for every read, edit and bash `cwd`.
- To fetch an unreferenced commit from a sibling clone, first run `git -C <src> update-ref refs/integ/<name> <sha>`, then fetch that ref. A fetch by bare hash fails.
- To compare content across clones, compare `git rev-parse <commit>^{tree}` run in each clone. Cross-clone `git diff` fails with an unknown revision.
- Archive every finished clone before removing it: format-patch files, `git bundle create` of base..HEAD, `git bundle verify` against a clone that has the base, and the dirty diff.

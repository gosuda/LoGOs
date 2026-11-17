---
name: worktree-review-fix-mutation-restore
description: 'Use when mutation testing inside a review-fix worktree after a parallel fixer wave, or when `bun x biome check` ignores worktree paths: restore with `cp` instead of `git checkout --`, and run the formatter from the worktree cwd. Not for creating the worktrees. Use `parallel-multi-pr-review-resolution` for the multi-PR fix campaign (flat or stacked).'
---

# Restore worktree mutations without wiping siblings

A review-fix worktree holds several uncommitted production edits from the fixer wave. One wrong restore command resets a whole file to HEAD and wipes the neighboring fixes while the tests keep passing, so nothing alerts.

## Procedure

1. Snapshot each file with `cp <file> /tmp/restore-<name>` before mutating it.
2. Restore from the snapshot with `cp /tmp/restore-<name> <file>`. Never use `git checkout -- <file>` here: it resets the whole file to HEAD. One mutation's restore, or a `fail()` helper that checks out every production path, would wipe the other fixes.
3. Keep a mutation `fail()` helper restoring only the file it mutated.
4. After the wave, confirm `git status` still lists every production file the fixer changed. If only tests remain, the production edits were wiped: re-apply them from the audited diff, not from memory of a later HEAD. One earlier wave lost `server-config.ts` and `ask-dialog.ts` hunks this way and had to re-apply them by hand.
5. Run the formatter with `cwd` set to the worktree, for example `bun x biome check --write packages/<pkg>/src/...`. Running `bun x biome check --write /abs/.worktrees/<pr>/packages/...` from the main checkout reports `No files were processed` because the paths are ignored.
6. Scope the proof to the package files touched plus `check:types`. Full-package `bun test` fails on host-environment tests the change never touched: git-diff truncation, the skills loader pulling `~/.omp/agent` skills, `/var/tmp` EACCES, and shell-snapshot mise. Quote those unrelated failures and do not treat them as the PR going red.
7. Append a new `kind` when adding a fixture variant to a discriminated union (`PollPlan`, poll plans, scenario enums). Dropping an existing kind such as `trailing-after-end` type-errors the later branches that still assign it. `bun test` can still pass when that branch is dead at runtime.

## Verify

After the wave, `git status` still lists every production file the fixer changed. Each mutation was observed red before its snapshot restore, and the scoped check plus `check:types` ran from the worktree cwd.

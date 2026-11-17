---
name: worktree-campaign-harness-traps
description: "Use when orchestrating delegated implementer lanes across git worktrees in this harness and a gate fails, work vanishes, or red/green evidence looks wrong: the six traps that fake or lose work and the gate conventions that catch each before publication."
---

# Worktree campaign harness traps

Six traps observed while orchestrating delegated lanes across `.outline/pr-wt/*` worktrees. Each fakes or loses work in a way a naive gate misses. Detection and recovery for each.

## 1. Session-root path resolution (loses work)

The edit/write tools resolve RELATIVE paths against the session root (the main checkout), not the caller's worktree, regardless of any bash `cd`. Hand edits with relative paths silently land in the wrong tree.

- Detect: `git status --porcelain` in the main checkout shows files no lane owns.
- Recover: copy the file into the owning worktree FIRST (`cp` + hash compare), then `git checkout -- <file>` on the main checkout. Never restore before copying — the main-checkout copy may be the only one.
- Prevent: absolute paths for every edit/write; verify each edit with `git -C <worktree> diff --no-ext-diff --stat`; broadcast the rule to every live lane at session start.

## 2. Shared CARGO_TARGET_DIR (fakes green)

Cargo's test-binary metadata hash excludes the workspace path, so two worktrees sharing one target dir serve each other's binaries. A base-red proof run silently executes the fix-built binary and passes.

- Detect: a failing-first pair where the base "passes" suspiciously fast or identically to the fix.
- Recover: delete the target dir, rebuild from scratch in a dir only that checkout has used, re-run.
- Prevent: one CARGO_TARGET_DIR (and TMPDIR) per checkout; red/green target dirs are single-use — once another checkout built into one, it proves nothing.

## 3. The cd-hook retarget (runs in the wrong tree)

A broken shell hook (`__zsh_like_cd` not found) makes `cd` fail silently mid-command; the remaining lines run in the previous cwd. Patch application "fails" (already applied) and tests run against the wrong tree.

- Detect: `git apply` reports "patch does not apply" for a patch that must apply, or tests pass that should fail.
- Prevent: never use bare `cd` in commands. Use `git -C <dir>`, absolute paths, or the bash tool's `cwd` parameter.

## 4. Synthetic-scaffolding leak (imports fake surface)

A restack/cherry-pick conflict's diff3 parent block (|||||||) can contain surface a stub base replicated but the real base never had. Taking "theirs" wholesale imports it, typically a call placed at the wrong lifecycle point.

- Detect: a test fails only on the restacked lane; the base tip passes it.
- Recover: diff the merged region against `git show <real-base-sha>:<path>`; delete the lines the real base lacks; amend into the owning commit.
- Prevent: audit every conflict hunk against the real base's file content; keep only the lane's own change.

## 5. Interceptor artifacts in source (compiles as nonsense)

Edits can leave harness artifacts like `__omp_shell("...")` in source where a call belongs, producing unknown-function and syntax errors.

- Detect: E0425 plus `error: unexpected string literal` at the same site.
- Recover: restore the intended call from surrounding style; fold into the owning commit.
- Prevent: scan changed files for `__omp_shell`, `__omp_`, `TODO`, `FIXME`, `unimplemented!` before yielding a lane.

## 6. The sccache gate environment (nothing runs)

The host wraps rustc in sccache, which intermittently breaks clippy's output parsing ("failed to parse process output: sccache ..."). A CLIPPY_RC=1 with that cause means the lane ran nothing.

- Recover: re-run under `env -u RUSTC_WRAPPER -u CARGO_BUILD_BUILD_DIR`.
- Prevent: prefix every cargo/nextest/ci-pr.sh gate command with that env.

## Gate conventions

- Read errors with `--message-format=short` and grep `: error:` anywhere in the line — clippy lint denials render as `error: <message>` and `path:line:col: error:`; a `^error` anchor misses both.
- A test-feature build can mask a lib-build break (cfg(test) imports covering ungated uses). Gate the plain lib profile, not only `--all-targets`.
- Attribution first: run the failing test at the base tip before blaming the lane. Base red = the lane's defect; base green = pre-existing or environmental — quote which tier.
- Fixups fold into their owning commit (`git commit --fixup=<sha>` + `GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`); the gate proves the final tree.
- Stage explicit paths only. Verify the main checkout ends at exactly the user's own modified files after every lane wave.
- A PR whose parent merged mid-fix: route the stranded fix to a follow-up PR and disclose the parent's merge in its body.

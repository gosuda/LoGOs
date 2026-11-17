---
name: stacked-pr-review-wave-bot-reconcile
description: "Run a multi-stack review-fix wave where a bot pushes its own fixes to the same stack branches: fan fixers, gate per worktree, adjudicate duplicate commits, rebase only genuine gaps, and stage replies for approval. Not for a single PR or a single branch."
---

# Run a stacked review-fix wave against a concurrent bot

Use when several stacked PR branches each carry unresolved review threads and a bot (or author) may push its own fixes to the same branches while fixers work.

## Fan the wave

1. Survey every stack PR in one batched GraphQL call. Store `thread_id`, `path`, `line`, `isOutdated`, and the first comment body per unresolved thread.
2. Group findings shared across branches by path plus normalized title. A shared finding belongs in the owning module once, then ports to the other branches.
3. Write one brief per PR containing the raw finding bodies, the design references, the wave-1 reference commits, and hard rules: work only in the assigned worktree, absolute paths, no commit, no push, no stash, no branch switch, no build, no test, no format, no thread reply.
4. Dispatch all briefs in one `task` batch. Adjudicate reported verdicts centrally; do not accept a fixer's FAILS or INVALID verdict without reading the cited file.

## Gate each worktree

Run in the worktree, one worktree at a time when they share a build directory:

- `rustfmt --edition 2024 --check` on changed files.
- `cargo check --workspace --all-targets --locked`.
- `cargo clippy --workspace --all-targets --locked -- -D warnings`.
- The package suites the diff actually touches.

## Expect a concurrent bot push

Before pushing, fetch the branch and compare:

```bash
git fetch origin <branch>
git rev-list --left-right --count origin/<branch>...HEAD   # left = theirs, right = yours
git log --oneline HEAD..origin/<branch>
git diff --name-only HEAD^..origin/<branch>                # what they touched
```

Verdict table per file:

| Their fix | Action |
|---|---|
| Equivalent behavior | Drop the local version. |
| Local only stylistically nicer | Drop it. |
| They missed the finding | Keep, rebased. |
| They fixed it without a test | Keep only the test, adapted to their code. |
| Their fix introduces a defect | Keep a fix for the new defect and state it plainly. |

Then apply it without force:

```bash
git tag local-wave<N>-<stack> HEAD          # keep the abandoned work reachable
git reset --hard origin/<branch>            # only for a fully duplicate commit
git cherry-pick <tag>                       # for a partially overlapping commit
git checkout <tag> -- <paths with the real gap>
git commit -m '<message naming only the gap>'
```

Push plain, never with `--force`. Report which local commits were dropped as duplicates.

## Traps seen in practice

- **Cargo target disk quota.** A shared `/tmp` cache with many worktrees exhausts inodes or quota; builds then fail with `Disk quota exceeded (os error 122)` and writes to unrelated paths. Free regenerable targets before a large wave, and give each wave one dedicated `CARGO_TARGET_DIR` instead of one per worktree.
- **utxo seed reader.** Wrapping the capped file in `BufReader` below the `TeeReader` keeps the digest on consumed bytes, but the outer `Take` binding no longer needs `mut`; `unused_mut` fails the clippy gate.
- **Body cache economy.** Caching materialized transactions and charging only the serialized block length undercounts, because each witness item owns a vector entry. Charge struct overhead plus script and witness bytes.
- **Chain bundle cache.** A `CachedBlock` that stores spans plus txids still needs the body to slice a transaction. Cache the materialized `Tx` per span instead, or the restore path re-reads and re-parses and a crash-injection test hangs until its 300 s wait expires.
- **Crash-threshold fixtures.** A test that injects a crash after a half-batch of rows only hangs if the writer never reaches that size. Reproduce at the base commit with the local patch applied alone to prove which file causes the hang, and check the batch size the real writer emits.
- **Clippy on test matches.** `single_match_else`, `assert_is_empty`, `use_self`, and `expect_used` fire only under `--all-targets`. Prefer `assert_eq!(value.len(), 0)`, `if let` plus `else`, `Self`, and a module-level `#[expect(clippy::expect_used, reason = "...")]` over blanket allows.
- **`#[cfg(test)]` accessors.** A helper used only by `#[cfg(all(test, feature = "x"))]` modules must carry that same gate, or it reports dead code and an unfulfilled expectation.

## Stage the outward writes

1. Build a disposition ledger with `thread_id`, verdict, commit, and the suite that proves it.
2. Quote the exact finding line in each reply. Answer NOT-A-DEFECT and INVALID with file:line evidence.
3. Re-survey before posting. New bot threads appear each push; a converging series shrinks toward the deliberately open set.
4. Hold every reply, resolution, and PR-body edit until the user approves the exact list. An ask-tool timeout that auto-selects approve is not consent.

## Verify

Every pushed branch shows `remote/local = 0  <n>` with a clean worktree, each PR head matches the local SHA, and the unresolved count fell by the number of threads the wave actually fixed.

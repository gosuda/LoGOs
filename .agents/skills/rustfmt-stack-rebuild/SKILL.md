---
name: rustfmt-stack-rebuild
description: Use when a local Rust commit stack fails cargo fmt --check on intermediate commits and every commit (each future stacked PR head) must pass the CI fmt gate without changing code or messages.
---

# Rebuild a commit stack as rustfmt-clean trees

Use this when CI runs `cargo fmt --all -- --check` before every other job. A single format commit at the tip leaves each intermediate stacked PR red, so CI runs nothing on it.

## Find where drift starts
- Extract each candidate commit (`git archive <c> | tar -x -C <dir>`) and run `cargo fmt --manifest-path <dir>/Cargo.toml --all -- --check -l`.
- Never pipe `git show <c>:<file>` into `rustfmt --check`. On stdin it reports no difference, so every commit looks clean.
- Split the drift by origin. Files already drifted on the publish base are not this stack's work. Files the stack's own commits drifted get fixed.

## Rebuild
1. On the base, run `cargo fmt --all`, regenerate the generated files (for example `cargo run --locked -p contract-index`), and commit once as S0 ("Format the files ... left unformatted").
2. Walk `git rev-list --reverse <base>..<tip>`. Assert no merges first. For each commit C:
   - check out C detached;
   - run `cargo fmt --all` and regenerate the generated files;
   - `git add -u`, then `T=$(git write-tree)`;
   - `N=$(git commit-tree $T -p $PREV -F <C's full message>)`, keeping C's author fields;
   - reset hard, set PREV to N, and append `C N` to a map file.
3. Point the branch at the final PREV.

## Prove nothing but formatting changed
- **Per commit:** files in `git diff --name-only C N` must be a subset of C's `cargo fmt --check -l` list plus the generated files.
- **Per commit:** `cargo check --locked --workspace --all-targets`, the generated-file `--check`, and `cargo fmt --all -- --check` must all pass. Run them with `git rebase -x`, and confirm the tip hash is unchanged afterwards.
- **Messages:** identical to the originals; no fixup or squash subjects.
- **Source-text scanners:** rerun any test that scans source text (for example an ownership scanner) on every commit whose formatted diff touches a scanned file.
- **Line-span citations:** list commits that touch sources cited by line span in generated files (for example `docs/lean/Extracted` `Source:` spans). Regenerate those files or report them.

## Parallel work on the same stack
- Fix workers may branch from a formatted snapshot of the tip (`fmt + regen` committed once).
- Before applying their patches onto the rebuilt branch, `git diff --stat <snapshot format commit> <rebuilt tip>` must be empty. If it is not, cherry-pick each fix with `-x` and resolve only the differing paths.
- Earlier per-commit evidence keyed by hash becomes stale after the rebuild. Re-prove it with the per-commit gates above, not by citing old hashes.

---
name: comment-purge-rust-workspace
description: "Use when removing comments or rustdoc from a Rust workspace in one or many crates, proving each edit is comment-only and keeping the clippy, fmt, deny, and test gates green."
---

# Purge comments from a Rust workspace without breaking code

Deleting comment lines is mechanical right up to the moment a worker deletes a signature line that shared a prefix with a doc block. Six crates broke that way in one campaign. The method below makes each deletion provable.

## Decide the boundary first

Ask the user which classes go. The answer determines everything downstream; do not infer it.

- Plain `//` comments, including trailing `code // note` forms.
- `///` rustdoc. If the crate publishes, rustdoc on `pub` items is contract text, not slop. Get an explicit percentage.
- `//!` module docs.
- `// SAFETY:` lines. These are lint-required when clippy denies `undocumented_unsafe_blocks`; count them before promising zero. Check the lint table in the root manifest first, then census every unsafe site and confirm each has an adjacent `// SAFETY:` at HEAD so you can prove you removed none.
- Config comments in `deny.toml` and `Cargo.toml`. Operators read the rationale for a pin or a ban; keep them unless told otherwise.

Report the floor honestly. If the remaining text is normative, stop and say so rather than deleting a requirement to hit a number.

## The only valid proof of a comment-only edit

```sh
git diff --no-ext-diff -U0 -- <path> | grep -E '^[+-]' | grep -vE '^(\+\+\+|---)' | grep -vE '^[+-][[:space:]]*//'
git diff --numstat -- <path>
```

Empty output and `0` in the first numstat column means every changed line was a comment. Two ways this silently lies:

- **External diff driver.** With `diff.external = difft`, plain `git diff` emits difftastic format and the grep matches nothing. Always pass `--no-ext-diff`, placed after the subcommand.
- **Partial-line edits.** Stripping a trailing comment from `foo(); // note` produces a code change. Either delete only whole comment lines, and leave trailing comments alone, or run the strip with a string-literal-aware scanner and accept that the proof will show the line.

## Repair, never hand-edit

When a crate stops parsing, regenerate that one file from the committed version with comment lines filtered out. This cannot lose code:

```sh
git show HEAD:<path> | awk '!(/^[[:space:]]*\/\// && !/^[[:space:]]*\/\/[[:space:]]*SAFETY/)' > /tmp/regen.rs
cp /tmp/regen.rs <path>
```

Exception: if the file carries an in-flight migration from another owner (a changed import crate, an adapted call), the HEAD recipe reverts their work. For those, filter the worktree text instead:

```sh
grep -vE '^[[:space:]]*//([^!/]|$)' <path> > /tmp/x && cp /tmp/x <path>
```

After any bulk pass, sweep for the code shapes a filter can eat: a brace-only line, a `fn` signature whose parameter list shares a prefix with doc lines, an enum variant line, a match arm.

## Shape the work

- One owner per path. Two workers on one directory produce interleaved edits and unprovable diffs; partition by crate, then by subdirectory, then by alphabetical file range when a crate is huge.
- Workers edit only. No `cargo`, no formatter, no commit: they share one index and one worktree, and a global `git add -A` sweeps a sibling's half-finished work into the wrong commit.
- Parent runs `cargo fmt --all` once per wave, then the gates. rustfmt decides layout from the token stream, so removing a comment that split a call lets it collapse; the check lane alone will not fix it.
- Check sub-workspaces separately. A tree with `fuzz/Cargo.toml`, `tools/ldk/Cargo.toml`, or a `[workspace]` table is invisible to root `cargo fmt --all`, `cargo check`, and `cargo deny`. Run `--manifest-path` for each.

## Gates after each wave

```sh
cargo fmt --all && cargo fmt --all -- --check
cargo check --locked --workspace --all-targets
cargo clippy --locked --workspace --all-targets -- -D warnings   # plus the CI feature-pinned lanes
cargo nextest run --locked --workspace
```

Clippy is where comment deletion bites twice: `too_long_first_doc_paragraph` fires when a survivor's first paragraph is long, and a `#[expect(..)]` that no longer triggers is an error once its subject is gone. Fix the first by inserting a blank doc line after the first sentence; fix the second by deleting the expectation.

Run each command unpiped and read `$?`. Piping to `tail` reports the filter's status, not the compiler's.

## Traps

- A bare `grep -c` over a file list returns nonzero on zero matches; wrap loops so one empty file does not abort the sweep.
- Consecutive `///` lines are one doc comment, so "paragraph too long" measures the whole run. Insert an empty `///` line after the first sentence.
- Two or more blank lines after a deletion are not a defect unless the file had one before; compare against the committed version before "fixing" them.
- `awk`/`grep` filters never touch `//` inside a string or raw string. Verify separately if a scanner strips trailing comments, and never edit a line containing `://`.
- Files that start with a blank line lost their `//!` module doc. That is acceptable only if the decision covered module docs; otherwise restore the one-line purpose.

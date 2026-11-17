---
name: comment-purge-proof-under-external-diff
description: "Use when parallel workers strip comments from a Rust workspace and claim \"comment-only\" proofs with git diff, especially when a repo sets diff.external (difftastic) or workers regenerate files from HEAD."
---

# Prove a comment purge and survive HEAD regeneration

Two traps make a "comment-only" claim false while every worker reports success. Both were hit repeatedly in one campaign over 670 Rust files with ~12 concurrent purge workers.

## Trap 1: `diff.external` makes `git diff` output unusable

If the repo sets `git config --get diff.external` (commonly `difft`), plain `git diff` prints difftastic's format, so `grep '^[+-]'` matches nothing and every proof passes vacuously. Check once, up front.

The only valid proof, per file:

```sh
git diff --no-ext-diff -U0 -- <path> \
  | grep -E '^[+-]' | grep -vE '^(\+\+\+|---)' | grep -vE '^[+-][[:space:]]*//'
git diff --numstat -- <path>     # first column must be 0 (deletions only)
```

`--no-ext-diff` is a `git diff` flag; `git --no-ext-diff diff` exits 129. Tell workers the exact placement, or half of them will report a CLI error as a clean run.

The filter proves only whole-line deletions. A partial-line edit (stripping a trailing `code // note`) always shows a non-comment pair, so either forbid trailing-comment stripping or accept a code-line diff and inspect it.

## Trap 2: regenerating a file from HEAD reverts a sibling's work

The sanctioned repair recipe:

```sh
git show HEAD:<path> | awk '!(/^[[:space:]]*\/\// && !/^[[:space:]]*\/\/[[:space:]]*SAFETY/)' > /tmp/x
cp /tmp/x <path>
```

It cannot lose code, which is why workers reach for it after a syntax break. It also silently restores HEAD state for every *code* line, so any concurrent migration in that file (a `serde_json` to `sonic_rs` swap, a re-export change) is undone. Symptom: `cannot find crate X` in a file nobody claims to have edited.

Rule: regenerate only files with zero changed code lines, or delete comments from the current worktree text instead:

```sh
grep -vE '^[[:space:]]*//([^!/]|$)' <path> > /tmp/x && cp /tmp/x <path>
```

Re-check `grep -rn <retired-crate> <paths>` after every regeneration wave, not just at the end.

## Syntax damage the filters do not catch

Comment-only edits still break compilation when a doc block owns the line below it. Observed shapes:

- A signature or struct field deleted with its doc block: report reads `unexpected closing delimiter` or `cannot find value X`.
- Match arms, enum variants, and `let` bindings deleted as "scaffolding".
- A trait declaration line removed, leaving `impl`-like methods with no owner: `unclosed delimiter` at the file's last brace.
- One doc line that carried a list marker (`- item`) merged with the previous sentence, producing "doc list item without indentation" when splitting long paragraphs mechanically.

Repair surgically from `git show HEAD:<path>` for the broken construct only, then re-run the proof. Do not reformat around the damage.

## Worker protocol that keeps this honest

- Workers edit and run their own scoped `grep` proof; the parent runs the compiler, the linter, and the tests. Workers sharing one worktree must never `git add` or `git commit`.
- One writer per path. When two slices overlap, reassign rather than letting both write; a worker picking up a file mid-edit will "repair" a sibling's in-flight comment state.
- Treat a compile error as proof the previous proof was wrong, never as a state to ship.

## Float parity after a JSON crate swap

If the campaign swapped JSON crates and a differential test now fails on a number, the writer is not at fault. Bitcoin Core prints doubles with 16 significant digits; that text parses back one ULP away from a shortest-round-trip writer. Compare within one ULP rather than relaxing equality globally:

```rust
fn within_one_ulp(a: f64, b: f64) -> bool {
    if a.to_bits() == b.to_bits() { return true; }
    if !a.is_finite() || !b.is_finite() { return false; }
    let ordered = |v: f64| { let bits = i128::from(v.to_bits()); if v.is_sign_negative() { -bits } else { bits } };
    (ordered(a) - ordered(b)).abs() <= 1
}
```

Clamp with `to_bits()` equality, not `a == b`, or `clippy::float_cmp` fails the `-D warnings` lane.

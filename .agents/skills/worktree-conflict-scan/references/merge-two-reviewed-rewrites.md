---
name: merge-two-reviewed-rewrites
description: "Resolve a merge where both branches independently rewrote the same subsystem under separate review; keep one side's reviewed shapes, port the other's intents, and purge residue."
---

# Merge two reviewed rewrites of the same subsystem

When a merge stops on conflicts but both sides are long reviewed lines that forked from a common ancestor and rewrote the same functions, block-level `@ours`/`@theirs` is wrong for entangled hunks and right for isolated ones. Proven on ruk `feat/hosted-forge` x `upstream/main` (K7 line): 9 blocks, two full rewrites of daemon streaming and deletion.

## Decision table first

For each conflict block, decide before touching text:
- **Ours-shape wins** when our side carries the later, repeatedly-reviewed contract (security gates, pinned error codes/messages, tests written against its messages).
- Theirs' distinct *intents* (not shapes) must still land: list each of their commits' behaviors and check whether ours' evolution already satisfies it. Most "competing features" are the same feature evolved twice.

## Resolution order

1. Resolve every block to the winning side's text via the conflict device. Never `@both` on competing edits; never hand-write glue inside blocks.
2. Sweep residue the auto-merge left OUTSIDE blocks: theirs-only functions (now uncalled or referencing fields the winning struct lacks), theirs' type aliases whose shape contradicts ours (e.g. an `Option<T>` alias over a `Result` loop), and theirs' helper structs. Dead-code clippy finds these after the compiler passes; run `cargo build` first, then clippy.
3. Purge weave/merge marker tails (`// refused_by:`, ` — scope`) everywhere; `git diff --check` plus grep.
4. Fix theirs' auto-merged TESTS to the merged contract, not to their old one: a test asserting removed behavior (e.g. sessionless opens, no-entry-restore-on-failed-rename) is updated to mint the precondition the merged contract requires, or deleted if it only tests a deleted helper. Deleting a production helper means deleting its dedicated test too.
5. When both sides implemented the same feature differently (e.g. two deletion-reservation designs), the union takes the winning side's skeleton and folds the other side's strictly-better semantics in: held-through-retirement reservations, entry restore on failed rename, stronger pre-destruction verification. Re-read both originals from `git show HEAD:<file>` and `git show <theirs>:<file>` — never reconstruct from the conflict hunk alone, because the auto-merge may have stacked both bodies (double `take_entry`, duplicated tails) and compile-success hides wrong behavior (second take always `None`).

## Verification

- The losing side's test family is the hazard: run the full family (`nextest -p <crate> -- <module>`), not just the failed test. Expect stale-assertion failures (error code or message changed by the union) and fix the assertions to the union contract only when the union deliberately changed that contract.
- Then the repo's full gate set. A green build with a red family means the union silently picked a side.

## Traps

- `sed -i` on conflicted regions: verify scope after; a global pattern can hit pre-existing correct lines.
- Guarded match arms (`Ok(n) if n > 0`) plus a literal `Ok(0)` arm are non-exhaustive to rustc — restructure to one unguarded arm with an inner branch.
- Conflict devices may report stale LSP diagnostics mid-resolution; trust the compiler after the file settles.
- Keep the merge commit message naming both sides' intents and the discarded shapes; future readers need to know theirs' shape was superseded, not lost.

---
name: comment-purge-campaign-orchestration
description: "Use when orchestrating a repo-wide comment or docs purge across many parallel workers: proves comment-only edits with diff.external-aware commands, keeps HEAD regeneration safe, and recovers from deleted code lines."
---

# Comment purge campaign orchestration

A repo-wide comment or rustdoc purge looks mechanical and is not. Parallel workers delete code lines while reporting clean proofs, and the proofs themselves are usually invalid.

## The proof is the whole job

A comment-only edit has exactly one deterministic proof. Get the command shape wrong and every worker reports success while the tree stops compiling.

```
git diff --no-ext-diff -U0 -- <path> \
  | grep -E '^[+-]' \
  | grep -vE '^(\+\+\+|---)' \
  | grep -vE '^[+-][[:space:]]*//'
git diff --numstat -- <path>     # first column must be 0
```

Empty output plus a zero added-column is the only acceptance evidence. Workflow:

1. Check `git config --get diff.external` first. If a tool such as `difft` is set, plain `git diff` emits difftastic output, and `grep '^[+-]'` proves nothing. `--no-ext-diff` belongs to the `diff` subcommand (`git diff --no-ext-diff`), never before it (`git --no-ext-diff diff` exits 129).
2. Require every worker to paste that command's output per file. Reject narrative proofs: "my deletions only touched comments" is not evidence.
3. Broadcast the corrected command the moment one worker reports a false clean. Workers who ran the wrong form must re-run.

## Markdown slices cannot use that proof

For prose purges the filter is vacuous: added lines are the deliverable. Give Markdown workers a different proof set, and say so in the task text:

- fenced code blocks and headings byte-identical to HEAD
- every kept path resolves (`test -e`), every anchor resolves
- hash, pin, and number token sets identical to HEAD (a rewrite silently corrupts a hex digest; run a set diff)
- normative keywords and clause IDs never decrease

## HEAD regeneration is the safe repair, and it has a cost

When a file loses a code line, do not hand-edit the region. Regenerate and filter:

```
git show HEAD:<path> \
  | awk '!(/^[[:space:]]*\/\// && !/^[[:space:]]*\/\/[[:space:]]*SAFETY/)' > /tmp/regen.rs
cp /tmp/regen.rs <path>
```

That filter cannot lose code. It can revert unrelated uncommitted work in the same file, which in a mixed campaign means other workers' migrations. Before regenerating, snapshot the tree so the loss is recoverable:

```
git stash create | xargs -I{} git update-ref refs/wip/<campaign> {}
```

Then tell each worker that regeneration may revert peer changes, and have the owner reapply them. Expect the compiler to surface exactly which files were reverted.

## Rules that prevent the failures

- Whole lines only. A trailing `code // note` line is not a comment line; deleting it is a code edit. Strip trailing comments with a string-aware scanner that skips `//` inside literals and after `:` (URLs), never with a regex.
- Never touch a `// SAFETY:` line when the repo denies `undocumented_unsafe_blocks`; a deleted SAFETY line fails clippy. Also scan for `unsafe` blocks that now lack one.
- Never delete an attribute, delimiter, macro fragment, or a lone doctest fence. Delete a fenced block whole or not at all.
- A `#[expect(..)]` whose lint no longer fires is a hard error under strict workspaces: removing the doc that made a lint fire can break the build.
- Emptying a file's module docs leaves a leading blank line; the formatter gate catches it, so run one formatting pass centrally at phase end, after all workers stop.
- Enforce one writer per path. Two workers on one file produce unresolvable mixed diffs.

## Phase gate

Per phase, run in order: `cargo check --workspace --all-targets --keep-going`, `cargo clippy --workspace --all-targets -- -D warnings`, one central `cargo fmt --all`, then `cargo nextest run --workspace --no-fail-fast`. Lint and format once, centrally. A worker never runs gates.

## Detection recipes

```
# plain full-line comments remaining
git ls-files '*.rs' | xargs grep -h '^\s*//[^!/]' | wc -l
# trailing comments remaining
git ls-files '*.rs' | xargs grep -hE '[^:[:space:]][[:space:]]*//[^!/]' | grep -vE '^[[:space:]]*//' | wc -l
# files that lost every line of rustdoc
# (blank first line where HEAD line 1 was //!)
```

## Traps

- A worker that reports "doc lines 132 of 133 cap met" may have also deleted four code lines it believed load-bearing. Read every "judged load-bearing but not preserved" report as a possible code-deletion signal, then check that file with `cargo check` on the owning crate.
- Quota exhaustion mid-slice leaves a slice untouched while its report claims progress. Verify with `git diff --numstat` per claimed file, never from the worker's summary.
- Docs caps applied per file destroy substance in small normative files. Apply the reduction target to the corpus in aggregate, and make "substance beats cap" an explicit instruction with a floor-report escape.

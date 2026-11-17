---
name: edit-tool-boundary-traps
description: "Use when the task is one of the Edit-tool recovery procedures: Procedure recovers from edit-tool corruption, marker mistakes, boundary splices, or missing snapshot tags. Read the matching references/<slug>.md for the situation detail."
---

# Edit-tool boundary traps

The `edit` tool's PUT/CUT operations are line-addressed and can silently split enclosing blocks. These traps have produced syntax errors repeatedly:

## Traps

- `PUT <N` inserts *before* line N. If line N is a closing brace (`}`), the inserted text lands inside the enclosing block and the brace then closes the wrong scope. To append at the end of a block, use `PUT >M` where M is the line *after* the closing brace, or anchor on the following item's header.
- `PUT N.=M` replacing a range that ends mid-block can drop the block's closing brace when the replacement body doesn't re-supply it. The tool may also auto-repair "boundary echoes" by dropping leading body lines — the result compiles or doesn't, but either way it isn't what you wrote.
- `PUT N.=M` where the replacement changes the `fn` signature line can silently drop the `#[test]`/`#[tokio::test]` attribute on the line above if the range accidentally consumed it — the function then compiles as dead code (`never used` error under `-D warnings`).

## Discipline

- After every structural edit (inserting a whole item, replacing a range that crosses a brace boundary), re-read the touched region before moving on. The tool's own warning ("introduced a syntax error", "auto-repaired a boundary echo") is the signal; absence of a warning is not proof.
- Prefer anchoring insertions on the next item's signature line (`PUT <N` where N is the `#[test]` or `fn` line of the *following* item) rather than on a bare closing brace.
- For test functions in lint-strict workspaces: check which lints the workspace denies in tests before writing the body (e.g. `expect_used` denied → return `io::Result<()>` + `?`; `unwrap_used` denied → `#[allow]` on `mod tests`). `#[expect(...)]` lists must name only lints the body actually triggers — an unfulfilled expectation is itself an error.

## Absorbed situations

- skill://edit-tool-boundary-traps/references/edit-find-without-replace-corruption.md (references/edit-find-without-replace-corruption.md): Recover when the edit tool corrupts a file by applying a Find block without its Replace (duplicated lines, missing braces); use python exact-replacement instead
- skill://edit-tool-boundary-traps/references/edit-tool-all-marker-trap.md (references/edit-tool-all-marker-trap.md): Use when an edit-tool multi-site Insert/Replace needs every match, or a literal \"*** All\" line or wrong indentation was just inserted; covers correct all-mark
- skill://edit-tool-boundary-traps/references/edit-tool-corruption-recovery.md (references/edit-tool-corruption-recovery.md): Use when an edit-tool result corrupts the file: PUT range drift, boundary echoes, a hunk in the wrong function, whitespace splice damage, or range-collision fro
- skill://edit-tool-boundary-traps/references/edit-tool-tag-recovery-large-files.md (references/edit-tool-tag-recovery-large-files.md): Recover edit tool snapshot tag when read on very large files omits the [path#TAG] header; retry rejected edit using the tag the error reveals."
---

# Edit tool
- skill://edit-tool-boundary-traps/references/recover-lane-edit-artifacts.md (references/recover-lane-edit-artifacts.md): Use when a delegated lane's tree shows unexplained compile errors, unstaged residue, or harness literals in source after edit-tool or ast_edit work: separates i

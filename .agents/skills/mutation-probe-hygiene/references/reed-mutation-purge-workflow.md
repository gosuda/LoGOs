---
name: reed-mutation-purge-workflow
description: 'Use when a plan or review asks to delete tests that catch nothing in reed: apply one source mutation at a time, run the scoped alcotest suite, restore, and keep tests whose mutation is caught. Covers the restore protocol with git-diff-empty, re-read, and rebuild-green proofs.'
---

# Reed mutation-proven test purge

Use when a plan or review asks to delete "tests that catch nothing" in /home/alpha/harness/reed, or when auditing whether a test earns its place.

## Protocol per candidate

1. Locate the candidate on CURRENT main: plan line numbers drift after dedup commits; grep the assertion text, not the line.
2. Apply ONE mutation to the library source named by the plan (e.g. break a table lookup, return an empty error, drop a validator).
3. Build only `test/test_rd.exe`, run `./_build/default/test/test_rd.exe test <suite>`, and grep `ASSERT|FAIL ` for the exact failing assertion, because the suite-name filter alone hides which check fired.
4. Restore the source exactly per the restore protocol below.
5. Verdict: mutation caught → keep the test (load-bearing). Mutation survived → the test is smoke-only for that mutation; delete it or strengthen its assertion.

## Mode: restore protocol

Applying a mutation is easy; restoring it exactly is where drift creeps in. A restore that drops a recursive call, a match arm, or a `;;` terminator produces a file that PARSES but is semantically broken; this broke `uniq` in lib/ask.ml (dropped `uniq (label :: seen) rest`, so only the first label was checked).

1. `git diff <file>` after the restore: it MUST be empty. Any diff means the restore drifted.
2. Re-read the restored region: confirm the control flow is intact (recursive calls, match arms, terminators), not just that it parses.
3. Rebuild + run the scoped suite; green confirms the restore, not just the parse.

Never trust the inverse edit: don't hand-write the inverse of the mutation; re-read the original region (from `git show HEAD:file` or the pre-mutation read) and PUT it back verbatim. The edit tool's PUT range can drop a boundary line.

## Unkillable-mutation traps (check before reading a survival verdict)

- `Jsont.Error.msg ""` still renders non-empty: jsont wraps the message with path/location context. `String.length error > 0` is unkillable by construction; substitute a mutation against a validator the test actually guards (e.g. drop the duplicate-label check, not the error text).
- `String.length x > 0` assertions are vacuous whenever another subsystem writes to the same channel (e.g. Config.load's "Created config.toml" fills stderr, masking a dropped login hint). Pin the literal needle instead.
- `String.for_all (fun c -> Char.code c <> 0x1b) ""` is true: an escape-free check passes vacuously on empty output; the content assertion (`length > 0`) is the real kill.
- Library-owned error phrasing (jsont's "Unexpected member") must not be pinned, since upstream can reword it. For library-owned rejections assert rejection only (`expect_error` already fails on `Ok`).

## Strengthening pattern

When a vacuous assertion survives, pin the repo-owned literal: `Test_support.contains ~needle:"rd login" error`, or a `(name, text, needle)` tuple in a `List.iter` table. Pin only literals this tree emits.

## Recording

Ledger line names each mutation, its kill mechanism, and the verdict, never "all caught" without the per-candidate evidence. Separate findings (validation gaps, feature gaps) are recorded as findings, not folded into the purge verdict.

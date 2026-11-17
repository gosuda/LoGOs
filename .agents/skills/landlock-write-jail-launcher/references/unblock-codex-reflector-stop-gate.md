---
name: unblock-codex-reflector-stop-gate
description: 'Use when the ODIN codex-reflector Stop hook re-blocks with exit 2 on deleted scratch files, oracle-faithful files, or superseded refactor snapshots. Remove only proven stale FAIL entries. Not for clearing genuine current failures.'
---

# Unblock a stale codex-reflector stop gate

The ODIN codex-reflector persists every FAIL verdict in `/tmp/codex-reflector-fails-<session_id>.json`, keyed by `file_path`.
On `Stop`, any entry causes an exit-2 block without re-review, showing only the top N entries.
An entry clears only when a later code edit to that exact path earns a PASS.

## Stale-entry mechanisms

- Deleted scratch or probe files cannot receive a later PASS because their paths no longer exist. Examples include `_probe*.tsx`, `zzz-*.mjs`, and `/tmp/*.mjs`.
- Do-not-patch files remain byte-faithful to an upstream oracle. Correctly leaving them unchanged prevents a later edit from clearing their entries.
- Superseded mid-refactor snapshots can remain after completed work passes. The completing edit did not touch the exact path required to clear the entry.
- These mechanisms explain persistent entries, not permission to discard existing-path feedback. Compare each claim against current code before classifying it as stale.

## Procedure

1. Identify the current run's state file unambiguously. Derive `<session_id>` from the current transcript filename stem. Build `/tmp/codex-reflector-fails-<session_id>.json` from that identifier.
2. If several `/tmp/codex-reflector-fails-*.json` files exist, do not guess or glob. Confirm the identifier matches the current run. Refuse recovery if that match cannot be confirmed. Never touch another session's file.
3. Read the whole state file and capture its snapshot. Do not limit inspection to the visible top N entries.
4. Partition entries by `os.path.exists(file_path)`. Classify deleted paths, including deleted scratch files, as stale.
5. For each existing path, compare its feedback against current code using `git show HEAD` and the working tree. Classify an entry as stale only if its claim no longer matches the code. Keep every FAIL whose feedback still describes current code.
6. Confirm the real gates pass on a clean HEAD. Include project tests, applicable byte-exact goldens or snapshots, and adversarial reviews.
7. Filter only entries proven stale through the preceding checks. Keep genuine current-code FAILs. Reset to `[]` only when every entry was proven stale.
8. Immediately before writing, re-read the state file. If it changed since the captured snapshot, abort and re-triage rather than overwrite. Another `Stop` or `code_change` hook may have appended a fresh FAIL that an overwrite would silently discard.
9. Write the filtered list to a temporary file in the state file's directory. Use `os.replace` to replace the state file atomically.

## Traps

- Repeated visible failures hide queued entries: inspect the complete state file, not just the displayed subset.
- Blanket resets silence genuine queued FAILs for the rest of the session. They reappear only on a future edit to that exact path.
- Removal authority extends only to provably stale state, never genuine current failures.
- Existing-path comparison, preservation of genuine FAILs, and passing real gates are mandatory before any write. When in doubt, keep the entry.

## Verify

- Compare the resulting list with the captured snapshot and the stale-entry classification. Every removed entry has evidence of staleness, and every genuine current FAIL remains.
- Confirm the real gates passed on a clean HEAD before the write.
- Confirm the pre-write snapshot comparison succeeded and replacement used `os.replace` with a temporary file in the same directory.

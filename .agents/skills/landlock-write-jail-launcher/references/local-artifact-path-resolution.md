---
name: local-artifact-path-resolution
description: "Resolve local:// artifacts within the active omp session without cross-session searches, unsafe cleanup, or truncated-byte verification."
---

`local://<name>` resolves to the active session's local artifact directory. It does not resolve to a global `~/.omp/agent/local` directory.

## Resolution

1. Use the exact internal URI with read, edit, or write. These tools support local:// directly. Do not guess a filesystem path.
2. For programmatic JSON processing, the eval prelude's `read('local://name.json')` returns the complete text without the display tool's truncation. Parse that text and print only the required fields/counts. Use the write tool for mutations.
3. If a real filesystem path is unavoidable, obtain the active session identity from an authoritative harness context or an already resolved path. Restrict discovery to that exact session directory and the complete basename. If identity is unavailable, remain with the URI or report that prerequisite. Never select a historical session merely because a basename matches.
4. Never recursively glob the session store to find, edit, or clean current-session artifacts. A wildcard such as `*test.txt*` also matches `branch-finish-latest.txt`. Similar-looking filenames do not establish ownership.

## Mutation boundary

- Edit only explicitly assigned artifacts. No opportunistic cleanup, file deletion, or traversal of other sessions.
- A failed edit on a nonexistent guessed path changes nothing. Correct the URI; do not widen a glob.
- Untracked artifacts are not disposable merely because they live under local/. Decision records and evidence belong to the user. Follow the required permission and recoverable-removal rules.
- An accidental out-of-scope mutation requires stopping that worker, reporting the exact targets, and recovering from exact original bytes or a verified backup. Do not invent replacement contents.

## Byte verification

Display reads can truncate large files even when a raw selector is requested. A shorter displayed string is not proof of on-disk truncation. Verify an on-disk file with a native checksum before taking corrective action. For restoration, compare against an independently recorded original digest or exact historical write payload. A matching digest establishes byte identity; a plausible recreation does not.

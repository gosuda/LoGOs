---
name: edit-tool-tag-recovery-large-files
description: "Recover edit tool snapshot tag when read on very large files omits the [path#TAG] header; retry rejected edit using the tag the error reveals."
---

# Edit tool: snapshot tag recovery on large files

The `edit` tool requires a `[PATH#TAG]` hashline tag produced by `read`/`grep` in the current session. On very large files (several MB), `read` output often shows no tag header, so `edit` rejects bare `[PATH]` and `[PATH#ANY]` inputs with "Missing hashline snapshot tag".

Recovery that works:

1. Read the target ranges anyway (needed to write PUT lines).
2. Submit the `edit` with any placeholder tag, e.g. `[path#XXXX]`.
3. The rejection error states `The current file hashes to #NNNN` and echoes the matched regions. Resubmit identical content with `#NNNN` — it applies.

Do NOT try to derive the tag yourself: `git hash-object`, file size, and mtime do not match the harness hash. The rejection echo is the authoritative tag source. One round-trip is cheap; use it instead of falling back to `sed`/`python` edits (forbidden by tool policy).

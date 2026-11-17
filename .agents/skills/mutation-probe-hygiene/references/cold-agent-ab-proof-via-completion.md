---
name: cold-agent-ab-proof-via-completion
description: "Use when proving a prose or instruction edit changes agent behavior with control/candidate samples, especially when task subagents fail with provider 403 attestation. Covers the stateless completion fallback, hash-verified prompt provenance, and marker scoring discipline. Not for code-level regression tests or ordinary unit proofs."
---

# Cold-agent A/B proof via stateless completion

Prove a document edit changed agent behavior. Compare a control tree against a candidate tree with identical prompts and fixtures, then score observable markers.

## 1. Materialize both arms

- Control: extract every document from version control at the pre-edit revision.
- Candidate: read the same paths from the live tree.

Verify both arms before sampling. A `git show` with the wrong path prefix yields empty files and silently invalidates the control.

```sh
git show "<rev>:skills/<path>" > "$P/arm1/<path>"
```

Check each file's size and sha256 against its source. Zero bytes is a failure, not an empty document.

## 2. Use the sampling route that works

Try `task` subagents first. When they fail before reading any file with a provider attestation error, such as `403 ... client_attestation_denied`, the failure is model routing, not content. Do not score it as data.

`model` is rejected for most agent types. Fall back to stateless completion calls, five per arm, same model, same fixtures:

```python
completion(FIXTURES, system=prompt_for_arm, model="default")
```

Collect the handles, then `wait(...)` once over all of them. Never serialize independent samples.

## 3. Prove prompt provenance by hash

Embed each document with its own hash, then recompute after assembly:

```
<<<DOC path=<path> sha256=<hex>>>
<document bytes>
<<<END path=<path>>>
```

Verify by re-extracting each payload and comparing sha256 to the header. A payload mismatch means the sample tested different bytes.

Build the two prompts with one function that takes only a root path. Any difference beyond document content breaks comparability.

Record the full prompt sha256 per arm. A `split`-based extractor adds a join newline per document; normalize by comparing against `live + b"\n"` or by using delimiters, and print the first differing offset rather than asserting a cause.

## 4. Score findings separately from mutation

Score the posture or judgment finding apart from the text change. A sample can report the right problem and still corrupt the artifact.

Read every marker hit before accepting a score. These produced false positives in practice:

- Inflections: a regex for `remove|replace` misses `replacing`.
- Identifier-only references: a wrapper named in code without the word "wrapper".
- Documented prefixes: `Anchor: <name>` and bracketed `[<name>]` both carry a tag.
- Absence of a positive anchor: an `unanchored: <reason>` fallback is a valid tag form when the item serves no anchor, so a fixture demanding a named anchor stays unresolved, not failed. State that limit explicitly.

Treat a marker as real only after reading the raw fields. Record which hits were scorer errors and which were genuine.

## 5. Gate the result

Require the target metric to improve and every no-regression metric to hold at the control level or above. Report per-fixture counts and the violation markers.

Write one durable record: revisions, per-path `git log -1 -- <path>`, hook output, prompt and payload hashes, all sample outputs, scorer corrections, and any unresolved fixture expectation.

Never present metadata or structural validation as behavioral evidence.

## Failure handling

- Subagent provider error: switch to completion calls, and name the rejected provider in the record.
- Unverifiable payload hash: rebuild the prompt from an explicit path-to-bytes map and rerun; never explain the mismatch away.
- Unresolved fixture wording: keep the finding, record the conflict, and do not claim the gate fully green.
- Concurrent tooling writes in the tree: preserve them, commit with an explicit pathspec list, and record any scope breach.

---
name: ground-doc-corpus-version-pins
description: 'Use when re-grounding version pins, dates, and support claims across a documentation or skills corpus with parallel subagents. Enumerates pins by syntax class, classifies four kinds of number, delegates disjoint edits, and re-verifies each claim against its live source. Not for auditing a delegated prose rewrite: use verify-delegated-prose-rewrite.'
---

# Re-ground version pins across a corpus

Grounding a corpus means every pinned version, date, and support claim matches its release channel at check time. The end state is the contract. Any file list built to reach it is only an enumeration, and enumeration is where this task fails.

## Procedure

1. Enumerate pins by syntax class, sweeping each class separately rather than running one grep. A single regex over `[0-9]+\.[0-9]+` returns mostly section numbers, ratios, and prose while missing pins written in other syntaxes.
2. Read every technology-status table in scope. Identity claims such as product renames and maintainer moves carry no version syntax, so no grep surfaces them.
3. List the files that carry currency claims but no grounded marker after the pass, and check that list explicitly. This audit finds the files the first enumeration skipped.
4. Classify every number into one of the four kinds below before editing it.
5. Fan the edits out to workers by disjoint file set. Give each worker its edits inline rather than a pointer to a plan, plus the shared pin-style contract and an acceptance grep.
6. Tell workers to locate each edit by matching quoted text, never by line number, and to report text-not-found instead of inventing an edit.
7. Re-check every delegated edit against the classes under Traps. Worker acceptance greps pass while leaving those defects behind.
8. Re-query each source API at the end and compare the answer against the written text. Re-fetch each feature-status record and diff it against the sentence now in the file. Re-fetch any upstream config whose identifiers changed, and confirm the emitted identifier is current rather than a legacy alias.
9. Run the manifest or version bump only after the content edits land, choosing the base from the remote rather than a stale planned value. Then run the repo gate and its manifest consistency check and report both exit codes.

## Syntax classes

| class | pattern | example missed by prose greps |
|---|---|---|
| machine-consumed literal | `version *[=:]`, `rev *:`, `uses *:`, `image *:` | `version = 0.27.0` in `.ocamlformat` |
| dependency spec | `"pkg": "^1.2"`, `pkg = "1.2"`, `pkg>=1.2` | `cxx-qt = "0.7"` |
| prose pin | `Tool N.N`, `vN.N+`, `as of <Month Year>` | `clap 4.x is current as of April 2026` |
| dated column or header | `Status (YYYY)`, `Snapshot date` | a table headed `Status (2025)` |
| identity claim | product renames, maintainer moves | Coq renamed to the Rocq Prover in 2025 |

## Four kinds of number

- Current-line pin: re-ground it. `React 19.2.x`.
- Version floor: a value a reader compares a local install against. Keep it exact and do not bump it because a newer release exists. `Kani 0.66+` stays at 0.66 when 0.66 is where the named feature landed, even at 0.67.
- Past event: a ship date or historical release. Leave it. `Tauri 2.0 shipped October 2 2024` does not rot.
- Machine-consumed literal: a value a tool parses. Keep it exact and verify the surrounding config still validates. Bumping `version =` in `.ocamlformat` requires checking the other options in that block still exist in the new release.

## Traps

- Variant spelling: a grep for `Style Dictionary 4` leaves `Style Dictionary v4` untouched. Re-grep each stale token with and without a `v` prefix, and as both `N` and `N.x`.
- Orphaned prose: deleting a code block leaves the paragraph that explained it dangling with no referent. Read the lines around every deletion.
- Punctuation drift: replacing `Snapshot date: April 2026.` with `Grounded: <date>` drops the sentence period when a sentence follows. Normalize header forms and count the variants.
- Label pasted into simulated output: an LTS or edition suffix belongs in prose but not inside a mocked tool readout. A detector prints `Django 5.2`, never `Django 5.2 LTS`.
- Scope overrun: workers chasing an acceptance grep edit lines outside their brief. Read those diffs, because the edits are often correct but unreviewed.
- Write-jailed commit target: in a submodule whose gitdir lives outside the writable boundary, such as `~/.claude/claude`, git operations fail despite correct POSIX bits. `git add`, `git commit`, and `git fetch` return `Permission denied` on `index.lock` or `FETCH_HEAD`. `git status --porcelain` shows the changes unstaged and `git ls-remote origin` still answers whether the remote moved. Finish the work, write the commit message outside the repo, and hand the user the exact commands. Never report the commit as landed without verifying the ref, even when an advisor asserts it exists. Use `odin-plugin-land-commits` for the landing procedure and `landlock-write-jail-launcher` for the jail diagnosis.

## Verify

Every currency claim in the corpus either matches its live source re-fetched at the end or carries an explicit grounded marker. The repo gate and the manifest consistency check both exit 0.

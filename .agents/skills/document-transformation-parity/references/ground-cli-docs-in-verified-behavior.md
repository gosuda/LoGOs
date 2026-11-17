---
name: ground-cli-docs-in-verified-behavior
description: 'Use when writing or auditing README, quickstart, or reference docs for a CLI or library. Every flag, default, transcript, and guarantee is executed or read from source, never templated or inferred. Not for auditing a config field table against code reads: use audit-documented-config-against-code.'
---

# Ground CLI docs in verified behavior

A documentation template is not the deliverable. Every factual claim must trace to a command run or a source line read. A README full of plausible-but-wrong defaults is worse than no README.

## Procedure

1. Audit the real state first, for example `gh repo view --json description,repositoryTopics,licenseInfo,stargazerCount` plus a check for `README.md`, `LICENSE`, `CONTRIBUTING.md`, and `.github`. Do not write until what is actually missing is known.
2. Extract the command surface, do not paraphrase it. Generate the command reference from real `--help` output.

   ```py
   top = run(["--help"]); block = top.split("Commands:")[1].split("Options:")[0]
   cmds = [re.match(r"^  (\S+)\s{2,}(.+?)\s*$", l) for l in block.splitlines()]
   # emit verbatim `<cmd> --help` in a fenced block per command
   ```

   Say in the doc that the blocks are verbatim, so a stale flag is a visible bug.
3. Read defaults from source, not from names. Find the constants, for example `const DEFAULT_*`, and the resolver function. A variable's name does not give its default or its precedence.
4. Build fresh before quoting a transcript. A prebuilt artifact may predate HEAD, so rebuild, confirm the tree is clean, then rerun every transcript.
5. Run the quickstart verbatim. Copy the exact block out of the doc and execute it, not an equivalent command.
6. Check links and anchors mechanically. Walk every `[x](y)` in every doc, resolve relative paths, and slugify headings to validate `#fragments`.

## Traps

- Inherited environment corrupts probes. A shell that sourced the tool's own `shellenv`, or any env-var-driven tool, exports variables that override what is being observed. Re-probe with `env -i HOME=$HOME PATH=... <cmd>` before documenting any default. This is the most common way a doc gets a default backwards.
- Same-name tokens that are not the thing. Grepping `PREFIX_[A-Z_]+` finds substitution placeholders such as `@@PREFIX_X@@`, constant names quoted in comments, and doc references, none of which are variables the program reads. Find the authoritative list, a `TRACKED_VARS`-style array or the parse function, and use that.
- `cmd | grep | tail` reports grep's exit status. The test runner can fail while the pipeline reports success. Use `set -o pipefail`, or redirect to a log and capture the exit code directly, for example `cargo test > log 2>&1; echo "EXIT=$?"`.
- Volatile counts rot. Grep-derived test counts drift from the real number and go stale on the next commit. Document test categories, not integers.
- Isolation claims are usually false. `Nothing outside this directory is modified` fails if temp, logs, or cache default elsewhere. Set every relevant path variable, run it, then enumerate what was created.
- Transactional and safety guarantees overreach. `Every mutation is journaled` is almost never true end to end, because downloads, caches, and post-commit cleanup usually sit outside. Scope the claim to the phase the code actually proves.
- Never fabricate a CI badge. No workflow, no badge. The same holds for coverage and download counts.

## Honest phrasing

| Tempting phrasing | Honest phrasing |
|---|---|
| `supports the same X as Y` | `reads a documented subset of Y's X` |
| `nothing else is modified` | `keeps A, B, and C inside this directory` |
| `every operation is confined` | `this component's destructive steps are confined` |
| `verified on Linux and macOS` | `live-verified on <arch> Linux; macOS is compile-checked` |
| `N tests` | `unit, boundary, snapshot, and end-to-end tests` |
| `production-grade`, `pure Rust` | delete; unprovable from a manifest |

## Publishing

- Docs are repository contents, not metadata. Repository description and topics may be set directly. README, LICENSE, and docs go on a feature branch with a PR, even when the tree is clean and already on the default branch.
- Split the commits by concern, because a license file is legally distinct from documentation.
- Put anything discovered but not fixed, such as a perf regression or a behavior gap, in the PR body as explicit non-goals with measurements.

## Verify

Every flag, default, transcript, and guarantee in the doc traces to a command run or a source line read. The quickstart block was executed verbatim, and every link and anchor resolves.

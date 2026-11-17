---
name: adjudicate-review-findings-against-contract
description: "Use when orchestrating repeated review and repair rounds with reviewer and fixer subagents, and findings keep coming back or flip direction between rounds."
---

# Adjudicate review findings against the contract

A review and repair loop does not converge when the orchestrator forwards every reviewer finding to a fixer. Reviewers of later rounds ask for the opposite of earlier ones, and each repair adds logic that the next round breaks.

## Before you forward a finding

1. State the contract first, in one place, and give it to every reviewer and fixer. Example for a linter: report only on positive evidence; stay silent when the tool cannot know; a report on correct code is a defect; a miss is a defect only when the documentation, the message, or a test promises it.
2. Judge each finding against that contract yourself. Trace the snippet through the code or run it. Reject a finding whose trace is wrong, and say why in the next brief so that it does not come back.
3. Classify the finding: false report, lost promised report, or accepted miss. An accepted miss needs a sentence in the documentation, not code.
4. When two rounds demand opposite behaviour, the rule has no single definition yet. Write the definition (which evidence counts) and give that to the fixer, not the two snippets.
5. Check the direction of an "over-suppression" finding before you accept it. Ask whether the tool can know the fact that the report needs. If it cannot, the silence is correct and the finding is an accepted miss. Write the correct-code twin of the reviewer's snippet (same shape, no defect). If the requested rule reports the twin, reject the finding.
6. A proof requirement belongs on the report side. A condition such as "assigned exactly once" in front of a silence turns an unknown case into a report. Remove it.

## Prefer rules that are sound by construction

- Replace per-case reasoning (one handler per statement kind, per-path minimums, guesses about what called code does) with a bound or a syntactic condition that can be stated in the documentation and checked by reading.
- After three rounds on the same mechanism, redesign it. Do not order a fourth patch.
- When one index gets a wider meaning for one reader, every other reader changes too. Give the new meaning its own index.

## Orchestration traps that cost rounds

- A gate command piped into `tail` or `grep` returns the exit status of the pipe. Capture the full output and check for the success line (`0 issues.`, `ok`) and for `FAIL`.
- Land each package from a clean worktree at HEAD plus that package only. A shared dirty tree does not build while other fixers work.
- Refuse to land a package that holds untracked scratch files (`*throwaway*`, `*stress*`, `*measure*`, `*probe*`, `*.test`, profiles).
- A fixer that reported can come back and edit again. Hash the package before the gate and after it, and refuse to commit when the hashes differ. Check the staged file list against the owned paths before the commit.
- Remove a scratch file from unpushed commits with a temporary index, `git commit-tree`, and `git update-ref <ref> <new> <old>`. The old-value argument makes the update fail when another landing moved the branch.
- One owner per package at a time. Steer a running fixer with a message; do not start a second one.
- Build a probe from the approved plan's own examples (reported and silent) and run it on every new head. It catches a repair that removes the main promised report.
- Keep a list of corpus lines that must report and must stay silent, and check it on every corpus run.
- Old binaries in `/tmp` can exhaust a tmpfs quota. A tool that cannot write can return fewer results with a normal exit status, so check the result count against the last run.
- A reviewer that read the working tree while a fixer edited it reports drift. Give reviewers a patch file and a fixed base commit.

## Stop rule

A package is closed when two consecutive reviews of its latest commits return no finding, or only items that the contract classifies as accepted misses and the documentation states.

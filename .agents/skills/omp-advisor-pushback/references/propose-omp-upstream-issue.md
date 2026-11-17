---
name: propose-omp-upstream-issue
description: "Use when asked to propose, draft, write, replace, close, or open an upstream GitHub issue or bug report against can1357/oh-my-pi. Not for committing, branching, or pull request work. Use oh-my-pi-upstream-cross-fork-execution."
---

This skill documents a bug or request against `can1357/oh-my-pi`, not a code change. For committing, branching, or pull request work, use `oh-my-pi-upstream-cross-fork-execution`.

## Rules

- The upstream repo's own AGENTS.md forbids commenting on or creating GitHub issues unless the user dictates exactly what to write. This skill carries a standing user-authorized exception scoped to issue creation only. Once invoked by one of the trigger requests and the mandatory self-review below passes, the skill calls `gh issue create` itself. No user pre-approval of exact title or body text is required. The source rule itself stays unchanged and unedited, and the exception does not extend to comments or closing.
- Confirm `gh auth status` separately, so filing is fast once self-review passes.
- Closing an existing issue is allowed only when the user explicitly asks to close that exact issue number.
- Avoid comments unless the user gave exact comment text.

## Procedure

1. Ground the root cause in code. Read the source path that produces the failing behavior, and cite exact `file:line` ranges for every claim.
2. Find the closest precedent unless the user restricts scope:
   ```bash
   gh issue list --repo can1357/oh-my-pi --search "<key terms>" --state all
   gh pr list --repo can1357/oh-my-pi --search "<key terms>" --state all
   ```

   When the user says source-only, skip upstream precedent and state that the draft uses source-only evidence.
3. Classify defect versus request. A defect or contract failure gets a bug-style draft, and a new capability with no broken contract gets an enhancement or proposal draft.
4. Frame bug-style by default for omp defects, hangs, performance stalls, TUI lags, and contract failures. Do not frame them as enhancement or optimization issues just because the fix is performance work. Name the violated contract or user-visible failure, and include the failure mode such as hang, stall, OOM, wrong output, or render lag. Avoid implementation-only titles that sound like optional cleanup.
5. Pick labels: `bug` when the finding is a defect or contract failure. Add subsystem labels such as `agent`, `tool`, `tui`, or `cli` when source evidence supports them. Add priority labels only when impact is concrete.
6. Use maintainer-friendly body sections, preferring `## Description`, `## Evidence`, `## Expected`, `## Actual`, `## Repro scenario` when available, `## Suspected code paths`, `## Acceptance`, and `## Open questions`.
7. Reference a supplied pull request number, for example from `oh-my-pi-upstream-cross-fork-execution`, with a `Related PR: #<number>` line near the top of the body. Omit the line entirely on the standalone path, because a pull request number is never required.
8. Scope claims to verified evidence. Use `can` and `may` for inferred impact, and never assert production frequency without logs or a repro.
9. Self-review the assembled title, labels, and body, then publish. The self-review is internal reasoning, not a user-facing stop. All three gates must hold:
   - warranted and not a duplicate: the precedent search found no existing issue or pull request already covering this, and the finding is not noise
   - well-formed: the body follows the section template, and every claim is source-grounded
   - grounded: exact `file:line` citations, bug-style framing for defects, and `can` and `may` scoping for inferred impact are met

   Call `gh issue create` immediately when all three hold. When self-review fails any check, fix the draft, or stop and report why filing is not warranted. A weak or duplicate issue is worse than none.

## Duplicate gate and the user override

When the precedent search finds an open issue with the same error string, present it and its fix PR, and do not file. The user may override in their own words, such as "publish it as new and non duplicate bug". An override is consent to file once; it does not license a comment, a close, or a second issue on the same defect.

On the override path, make the new report carry what the duplicates do not. State the distinct trigger, the code gap, or the wider blast radius, and cite the earlier issues in a `## Related` section that names their state: open, labeled duplicate, or an open fix PR with its last update date. A maintainer must be able to fold it without re-reading your evidence.

## Traps

- `gh issue create --label` can accept a call and drop every label. Verify with `gh issue view <n> --json labels` before claiming labels landed. A follow-up `gh issue edit --add-label` then fails as `GraphQL: <account> does not have the correct permissions to execute AddLabelsToLabelable` on repos where the authenticated account is not a maintainer. Report the unlabeled issue and stop; do not retry and do not open a second issue.
- Confirm a label exists with `gh label list --repo <repo> --search <term>` before passing it. `--search` matches substrings, so a `muse` search may list `provider:muse` and hide the presence of `provider:muse-code`; search the exact name when the distinction matters.
- The agent log directory `~/.omp/logs/http-400-requests/` is the primary evidence source for provider 400s, and it holds failures from every provider. Select by `.provider` and `.errorResponse.message`. Read whether each failing request carries the feature under test, for example non-zero `reasoning` items with `encrypted_content`, rather than only counting files.
- Never paste into GitHub: encrypted reasoning blobs, credential material, raw prompt text from internal instruction files, or absolute local paths. Cite the request field names and counts instead.

## Replacement flow

1. Inspect the issue state and labels when the user says an existing issue was misflagged or misclassified.
2. Close the issue when the user explicitly named the number and asked to close, adding no comment unless exact comment text was provided.
3. Draft a brand-new bug-style replacement when the finding is a defect.
4. Self-review the complete replacement title and body against the gates, create it with `bug` labels, and report both links.

## Verify

The draft checklist passes. Exact `file:line` citations, bug-style framing, and a `bug` label for defects. `Expected` states the violated contract, and `Actual` states the observed or source-confirmed behavior. `Acceptance` is testable, open questions are explicit, and unknowns are not asserted.

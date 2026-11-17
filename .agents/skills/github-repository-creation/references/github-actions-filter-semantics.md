---
name: github-actions-filter-semantics
description: "Verify GitHub Actions branch/tag/paths filter patterns (+ and ? are quantifiers, not fnmatch literals) before flagging or rewriting them"
---

Use when reviewing, auditing, or editing GitHub Actions `on.push.tags`, `branches`, `paths` filters or any workflow trigger pattern, and before committing or reverting a "broken glob" fix.

GitHub Actions filter patterns are NOT plain fnmatch. Per the workflow-syntax filter-pattern cheat sheet (docs.github.com):
- `+` matches one or more of the preceding character or character class
- `?` matches zero or one of the preceding character
- `*` matches zero or more characters (not `/`); `**` crosses `/`
- `[a-z]` and `[abc]` are character classes; `!` negates; `.` is literal

Consequence: `v[0-9]+.[0-9]+.[0-9]+` is a CORRECT semver tag trigger (one-or-more digits per component, literal dots). Flagging it as "regex in glob context" is a false positive, and replacing `+` with `*` broadens the trigger (e.g. `v1.2.3-beta` then matches `[0-9]*`) and can make later strict-version gates fail runs that should never have triggered.

Procedure:
1. Before accepting any finding that claims a GitHub filter pattern is wrong, check the pattern against the cheat-sheet semantics above; do not assume fnmatch.
2. Quote the doc line in the finding verdict (true or false positive).
3. When the trigger must stay strict, prefer the `+` form and enforce exact agreement in a verification script (the trigger selects candidates; the script is the precise gate).
4. Remember reviewers and file-read verification both stop at the text: the semantics, not the bytes, are what got checked wrong.

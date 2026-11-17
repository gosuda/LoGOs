---
name: gh-graphql-jq-pagination
description: 'Use when combining gh api graphql --paginate --slurp with jq and hitting "Argument list too long", double-nested page arrays, or "undefined filter" from def in the local jq clone.'
---

# gh graphql pagination with jq in this harness

Three gotchas recur when piping `gh api graphql --paginate --slurp` into jq here:

1. **Argv limit.** Passing paginated JSON through `--argjson "$var"` dies with
   `jq: Argument list too long` (shell exit 126) once a PR or query result is
   large. It failed in practice on a PR with ~25+ verbose review threads.
   Fix: write each page stream to a temp file and feed jq with `--slurpfile`.

2. **Double array nesting.** `--paginate --slurp` always emits an array of page
   responses (even for one page). `--slurpfile` then wraps the file contents in
   one more array level, so the variable becomes `[[page,...]]` and indexing
   `$x[0].data` fails with "cannot index array". Normalize before use.

3. **No `def` support.** The local jq clone rejects function definitions
   ("undefined filter" even when the def precedes use). Inline the
   normalization instead of defining a helper.

Working shape (rename to `$tp`/`$cp`/... to avoid shadowing when rebinding):

```bash
threads_file=$(mktemp "${TMPDIR:-/tmp}/prefix.XXXXXX")   # one per stream
trap 'rm -f "$threads_file"' EXIT
printf '%s' "$threads_pages" > "$threads_file"

jq -n --slurpfile tp "$threads_file" '
  (if ($tp[0]|type) == "array" then $tp[0] else $tp end) as $threads |
  ($threads[0].data.repository.pullRequest.author) as $author |
  [$threads[].data.repository.pullRequest.reviewThreads.nodes[]] as $all |
  ...'
```

The normalization covers both shapes: array of pages (takes `$tp[0]`) and a
bare single object (keeps `$tp`, which then holds `[obj]`).

Also remember: `gh api graphql --paginate` only follows the outermost
pageInfo per response; fetch each top-level connection (threads, comments,
reviews) in its own paginated query.

Fixed example lives in the odin-git resolve-pr-feedback skill:
`scripts/get-pr-comments` (commit "Read paginated reviews from files in
get-pr-comments", verified live on the PR that had failed).

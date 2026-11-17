---
name: fetch-hidden-coderabbit-findings
description: 'Use when CodeRabbit quiet mode folds most findings into the review body instead of inline threads: extract body-folded sections, outside-diff-range comments, and failed-to-post batches, then answer them in one top-level comment. Not for counting thread resolution: use audit-review-thread-accounting.'
---

# Find the CodeRabbit comments that are not threads

Unresolved review threads are not the finding set. CodeRabbit in quiet mode posts only `the most important comments` inline. Everything else is folded into the review body. GitHub also rejects large inline batches, producing a second review whose body carries the dropped comments. A run that resolves every thread can still leave most findings unread.

## Procedure

1. Read the ground-truth line at the top of the `CHANGES_REQUESTED` review body: `**Actionable comments posted: 23**`. Reconcile the thread count against that number before believing either one.
2. Fetch the reviews with pagination, then process in code. Query `reviews`, not just `reviewThreads`, and do not stop at the first CodeRabbit review.
3. Extract the hidden findings from the review body:

```python
def unquote(text):            # body sections are blockquoted
    return '\n'.join(l[2:] if l.startswith('> ') else ('' if l == '>' else l)
                     for l in text.splitlines())

def drop_details(text, titles):
    pattern = re.compile(
        r'<details>\s*\n<summary>(?:' + '|'.join(titles) + r')[^\n]*</summary>.*?</details>', re.S)
    prev = None
    while prev != text:       # nested; run to fixpoint
        prev, text = text, pattern.sub('', text)
    return text

body = drop_details(unquote(review_body),
                    ['🤖 Prompt for AI Agents', '🧩 Analysis chain',
                     '📜 Review details', '🔇 Additional comments'])
```

   Unquote first, or the `<details>` regex never matches the `> `-prefixed markup. Run the removal to a fixpoint, because the blocks nest.
4. Slice the remainder on the three section summaries and write each to a file. Each finding starts with a line like `` `1337-1377`: _🩺 Stability & Availability_ | _🟠 Major_ | _🏗️ Heavy lift_ ``, and the enclosing `<summary>crates/foo/src/bar.rs (1)</summary>` gives the path.
5. Group findings by file across all four sources: inline threads plus the three body sections. Two fixers never share a file.
6. Answer the findings that have no thread ID in one top-level PR comment that quotes each one. They cannot be resolved through the thread API. Dropping them silently because they are unresolvable is how a review round gets most of its findings ignored.

## Traps

- The failed-to-post batch is a distinct review node seconds after the first, not a section of the first review body.
- `⚠️ Outside diff range comments` hold real findings on lines the diff does not touch.

## Verify

The top-level comment quotes one finding per line from all three body sections. The per-file grouping shows no file assigned to two fixers. The count matches the `Actionable comments posted` number.

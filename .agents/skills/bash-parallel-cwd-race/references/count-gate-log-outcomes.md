---
name: count-gate-log-outcomes
description: Count pass/fail from a test-harness log that has ANSI colour and a timing column; also proves a dispatch change with a red proof. Use when a gate count looks like 0/0/0 or a suite count disagrees with the log.
---

# Counting gate outcomes from a harness log

Harness logs add ANSI colour and a timing column, so a plain `grep 'OK$'` matches nothing and reports a silent zero. Read the harness summary line first; count lines only when no summary exists.

## Procedure

1. Keep the raw log. Write the cleaned copy separately so the raw evidence survives.

```bash
sed -E 's/\x1b\[[0-9;]*m//g' raw.log | tr -d '\r' > clean.log
```

2. Try the harness's own summary line before counting anything.

```bash
grep -aE "^ +Summary|tests run:" clean.log | tail -2
grep -a "oldtest: files" clean.log
```

3. When there is no summary, count with the timing suffix in the anchor. A trailing time means `OK$` never matches.

```bash
grep -c ' ms OK$' clean.log
grep -c ' ms FAIL$' clean.log
grep -c '^RUN' clean.log
```

4. Attribute failures per file, not per log, so one cause is visible across many files.

```bash
awk '/^-------- Running tests from/{f=$NF} /FAIL$/{fail[f]++; total[f]++} /OK$/{total[f]++} END{for (k in fail) printf "%4d/%4d %s\n", fail[k], total[k], k}' clean.log | sort -rn
```

5. Cluster the messages by error code before proposing any fix, and sample each code. One code often carries several causes.

```bash
grep -aoE "E[0-9]{3,4}:" clean.log | sort | uniq -c | sort -rn | head -12
grep -a "E<code>:" clean.log | head -3
```

6. Treat a harness timeout as a partial measurement. Say so in the report, name the last test reached, and call both counts lower bounds.

## Checking that the count is real

- A count of `0 0 0` with a nonzero exit means the selector or the anchor is wrong, not that the suite passed.
- A path selector usually needs the full relative path including its extension. `TEST_FILE=test/functional/plugin/cfilter_spec` reports "test path not found" and runs nothing; `.../cfilter_spec.lua` runs the tests.
- Report the exit status next to the counts. Exit 1 with tests run is a measured red gate; exit 1 with no tests run is a setup failure.

## Red proof for a dispatch change

A regression proves nothing until it fails against the unfixed code. Run both states and keep both outputs.

- Disable the branch by substituting a neutral value in the `match`/`if` arm, for example replacing a handler call with `Flow::Normal`. Keep the surrounding types intact.
- Do not disable by deleting the call and binding it to `_`, because a generic function used as a value fails type inference and the failure is a compile error, not a behavioural red.
- After the red run, restore the branch and re-run the same focused test to green.
- Record the red state in the ledger or report, not only the green one.

## Formatting without baseline churn

`cargo fmt -p <crate>` rewrites the whole crate, including regions that were already unformatted before your change. Check before staging:

```bash
cargo fmt -p <crate> -- --check 2>/dev/null | grep -c '^Diff in'
git diff --stat
```

Apply only hunks inside your own new code, and revert every file that shows pre-existing churn (`git checkout -- <paths>`), then re-apply your edits.

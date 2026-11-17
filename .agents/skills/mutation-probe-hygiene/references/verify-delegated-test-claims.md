---
name: verify-delegated-test-claims
description: 'Use when a subagent or contributor reports that new tests cover a fix, before accepting the work, committing, or replying to a reviewer that a finding is closed.'
---

# Verify delegated test claims

A returned report saying "tests added, all passing" is a claim, not evidence. Two failure
shapes recur and both survive a reading of the diff:

1. Filter theater. `cargo nextest run -p crate name_a name_b` silently ignores names that
   match nothing and reports `1 test run: 1 passed`. A report claiming "5 run, 5 passed"
   can be one test.
2. Vacuous tests. The test exercises a path that does not reach the guard it claims to
   protect, so deleting the production fix leaves it green.

## Check the count

Re-run the reported filter yourself and read the `Summary` line. If the count is lower than
the report claims, every other claim in that report is now unverified: recheck the
`files_changed` field too; an agent that miscounted tests often also reported no files
changed while adding one.

## Mutation-check every guard

For each production line the fix added, delete it and confirm exactly one test fails.

```bash
cp src/file.rs /tmp/f.bak
python3 - <<'PY'
p='src/file.rs'; s=open(p).read()
old="<the guard, verbatim>"
assert s.count(old)==1
open(p,'w').write(s.replace(old, "<what it replaces>"))
PY
cargo nextest run -p crate <filter> 2>&1 | grep -E 'PASS|FAIL'
cp /tmp/f.bak src/file.rs
```

Guards mask each other. If removing guard A leaves the test green, the failure may be caught
downstream by guard B. Remove each guard separately, and require a distinct failing test
per guard. One test failing for two guards means one guard is untested.

## When a test does not bite

Do not weaken the assertion to make it pass. Find what the test actually observes:

- Baseline the expectation. Run the same scenario with the bug-triggering part disabled.
  If the baseline produces the same output as the "buggy" run, the assertion was never
  measuring the defect.
- Check the post-condition matches the operation. Asserting a record is gone after an
  operation that only unlists it will fail for a reason unrelated to the finding.
- Prefer a witness the operation must produce. An event log naming which items were
  reached beats an inferred state check, which a never-touched item can satisfy by accident.

## Seed the requirement upfront

Put this in the dispatch prompt so the evidence comes back in the report:

> A test that passes with your change reverted proves nothing. Verify each new test fails
> against the unfixed code and put the observed failure text in `validation`.

Agents given this return real `left:`/`right:` output. Agents not given it return counts.

## Do not let the check become the work

The mutation check is minutes, not an investigation. If a test resists three attempts, the
likely cause is that the production fix already existed and the finding is stale: verify
with `git log -S` or by reading the committed code, then report the finding as already
addressed rather than manufacturing coverage for it.

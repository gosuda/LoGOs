---
name: audit-gate-script-by-bug-injection
description: 'Use when a purge or cleanup ask targets a gate, linter, or verification script, or an advisor calls one of its branches dead code. Inject one bug per check before deleting anything. Not for auditing a test suite after a default flip: use audit-tests-when-flipping-production-default.'
---

# Audit a gate script by bug injection

A checker script such as a pre-commit hook, license gate, or config linter has no test suite. Reading the code produces confident wrong answers. A fixture and targeted mutations produce a verdict.

## Procedure

1. Require a path override such as `--root` or `--config`. If paths are hardcoded, copy the script to a scratch directory and patch the copy.
   Never mutate the real script in place.
2. Extract the script's data tables by parsing its source, not by hand-copying. Scope the extraction to the literal block. Example for a Python allowlist:

```python
block = src.split("ALLOWLIST = frozenset(")[1].split(")")[0]
ALLOW = sorted(re.findall(r'"([^"\n]+)"', block))
```

   A loose repository-wide regex also captures argument-parser flag names and silently poisons the fixture.
3. Build a clean baseline fixture and prove it exits zero. If the baseline reports violations, every later scenario is noise. This is the step most audits skip.
4. Inject exactly one bug per scenario, one scenario per check, and diff violations against the baseline so attribution is unambiguous.
   Assert the specific violation string, not just a nonzero exit.
5. Mutate a copy of the script against the real repository for any branch called dead. Example:

```python
mutated = src.replace(dead_branch_source, "")
assert mutated != src, "mutation did not apply"  # never skip this
open("/tmp/mutant.py", "w").write(mutated)
# run mutant AND original against the real tree; compare exit codes
```

   Original exits zero and mutant exits one means the branch is load-bearing and the dead-code claim is false.
6. Clean up scratch artifacts. Confirm `git status --porcelain` is empty when the audit started clean. An audit leaves no trace.

## Verdicts

| Observation | Verdict |
|---|---|
| Catches its injected bug on an isolated baseline | Keep |
| Mutation makes the real repository fail | Keep, the branch is live regardless of row count |
| Exits zero with the bug present | Delete, citing the scenario |

## Traps

- `grep -c '[*?[]'` can return zero even when glob metacharacters are present. Use `grep -Fc '*'` for a literal asterisk check.
- Calling a branch speculative can delete working behavior. Count the current tree before accepting claims that a state never existed.
- A tombstoned row whose file still exists is not merely hygiene. The manifest claims removal while the file still ships.
- Deleting the checker while keeping its data file makes the manifest hand-maintained. Report that consequence explicitly.

## Reporting

- State the verdict per check in a table with the injected bug and the observed exit codes.
- When the finding is that nothing should be deleted, report that plainly rather than manufacturing a deletion.
- If the user then directs deletion anyway, execute the authorized deletion. State the concern once. Record in the commit body what coverage was actually lost.

## Verify

Every check has a verdict row with injected bug, specific violation, and observed exit codes.
The working tree is clean after the audit.

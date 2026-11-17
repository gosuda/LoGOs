---
name: thin-always-loaded-doctrine-into-glob-rules
description: 'Use when cutting always-loaded ODIN doctrine blocks down to pins or headers and porting the removed practice into a glob-triggered rule layer that only omp reaches. Not for editing the carriers in place. Use omp-doctrine-cascade-edit.'
---

# Thin always-loaded doctrine into glob rules

The cascade mechanics live in `omp-doctrine-cascade-edit`. A thinning pass moves content out of the always-loaded carrier into `~/.omp/agent/rules/*.md`, which only omp reaches. Claude and Codex have no glob layer, so anything ported is gone from those two homes. Get that loss accepted explicitly before cutting.

## Procedure

1. Get the cross-harness loss accepted explicitly before cutting anything: `~/.omp/agent/rules/*.md` reaches only omp, and Claude and Codex have no glob layer.
2. Harvest the source text into a scratch JSON under `.outline/worktree/`, never `/tmp`, and keep it until the port is verified.
3. Port leftover clauses one at a time, appending only clauses not already covered by sibling `*-practice.md` or `*-pitfalls.md` files, joined by `; `.
4. Regenerate and run the gates: `python scripts/gen_ttsr_catalog.py --write`, then `python scripts/ttsr_verify.py --json`, requiring `fatal: false` and exit 0. A new rule file that is not in the catalog never routes.

## Port per clause, never per paragraph

- Appending the whole leftover duplicates the half already covered by `*-practice.md` or `*-pitfalls.md` siblings and works against the pass. Check each clause:

```python
for c in leftover.split(";"):
    c = c.strip()
    spans = re.findall(r"`([^`]+)`", c)
    covered = all(s in blob for s in spans) if spans else " ".join(c.split()[:5]) in blob
```

- Append only uncovered clauses.
- Expect roughly a third of stacks to be fully covered and to get nothing.

## The no-loss gate trap

- Identifier-superset checks require every backticked span and version in the old block to still exist somewhere. They are standard for relocation passes and wrong for a deliberate drop.
- If the user approved dropping version pins, the superset set will never be empty.
- Decide up front which absences are sanctioned, classify each one against the approving rule, and report the residue honestly.
- Never write `superset holds` when it does not, and never silently widen the gate to make it pass.

## Probe naming

- A check called `restored-or-major` that passes on `m.rsplit('.',1)[0] in text` cannot distinguish a restored patch pin from a merely present major, so it self-confirms.
- Name the probe for what it actually tests, or assert the exact token.

## Pin defense

- Advisories will demand exact patch pins for products that the approved rule only requires a major for. They will also cite each other's unrestored examples as the restored precedent.
- Before arguing, `sed -n '<line>p'` the plan's own rule sentence and answer from that text.
- Watch for the inverse defect in the same pass: over-restoring precision on one line while the rule asked for a major.

## Checks that earn their place

- Owner literals: every literal an earlier dedup cited as justification must still be present, by exact string, in all nine carriers. A paraphrase during the move orphans that earlier deletion.
- Block identity: one sha per shared block across all nine carriers, before and after push.
- Re-derive coverage counts live at execution time. Counts typed from a planning conversation drift, and one stack wrongly listed as fully covered would drop a clause silently.

## Commit message files

- Use `.git/COMMIT_MSG` inside the repo or clone.
- `/tmp` is forbidden by the workspace mandate.

## Verify

- `python3 scripts/ttsr_verify.py --json` reports `fatal: false` and exit 0, and the new rule routes in the regenerated catalog.
- Every uncovered clause landed in the rule layer, and every sanctioned absence is classified against the approving rule in the report.

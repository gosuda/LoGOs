---
name: run-unlazy-orchestrated-gates
description: 'Use when running the unlazy skill in orchestrated mode (tree 4+), authoring .outline/GATES.md or leaf gate ledgers programmatically, or reporting gate status. Measure with the shipped gate_check.py, prove --status inert, and read counts rather than exit codes. Not for proving a test fix by source mutation. Use prove-test-fix-not-just-green.'
---

# Run unlazy gates in orchestrated mode

The unlazy skill ships two gate grammars, and only one is enforced. Measuring against the wrong one produces a confident, wrong report.

## The two grammars

| Grammar | Shape | Status |
|---|---|---|
| `references/dispatch-gates.md` | `^- \[([ x])\] ([A-Za-z0-9][A-Za-z0-9._-]*): (\S.*)$` plus an `OWNS:` header, two-space-only fields, no continuation lines | reference only, unenforced |
| `scripts/gate_check.py` | `GATE_RE` accepts any checkbox value and no colon after the id, `ATTR_RE` accepts any indent | the tool the contract names for done |

## Procedure

1. Measure with `scripts/gate_check.py`, never the reference grammar. `OWNS` appears only in the reference: grep the whole skill directory to confirm it is absent from `assets/gates.md`, `scripts/gate_check.py`, and the skill's own instructions.
2. Report the tool's verdict and cite the reference only as an unenforced lint gap, clearly separated. A hand-written ledger using `- [x] G-S3 outcome text` (no colon) with multi-line prose evidence parses fine under the tool and fails hard under the reference regex.
3. Prove `--status` is inert before running it: orchestrated mode forbids executing a CHECK without an approval binding. Read `main()` rather than trusting the usage text, and look for the guard that skips execution:
   ```python
   needs_run = not status_only and gate["check"] and (not gate["checked"] or pending_evidence)
   ```
   Without that line, do not run it.
   ```bash
   python3 <skill-dir>/scripts/gate_check.py --status .outline/gates/leaf-*.md
   python3 <skill-dir>/scripts/gate_check.py --status .outline/GATES.md
   ```
   There is no `--help` flag: `gate_check.py` prints `gate-check: unknown option`. Usage is `gate_check.py [--status] [--timeout N] [file ...]`.
4. Read the counts, not the exit code: abandoned gates are skipped before the unmet tally, so `gate_check.py` exits 0 with abandonment present, printing `ALL MET (N met, M abandoned)`. Orchestrated done requires abandonment equal to 0, and any abandonment is a handoff. In status mode the root file with only unmet gates also exits 0. Only run mode exits 1 on unmet.
5. Cross-check every checkable evidence token (skill counts, registry entries, path existence) against the current surface before repeating a pass. Status mode re-executes nothing. A stale leaf ledger from a superseded wave reports `ALL MET` while every CHECK inside it reads a tree that no longer exists. Parent reverification would fail it.
6. Watch for gates whose EXPECT certifies non-completion: `EXPECT: blocked` or `EXPECT: NOT_YET` are green because a block held, which is not evidence the work happened.

## Authoring the tree programmatically

- Generate the tree from one `eval` cell with two helpers when ten or more gate files would drift by hand. Parse with `--status` as the smoke test: expect `N gates`, `UNMET: N (met: 0)`, and exit 1 for leaves.
- `leaf(id, name, scope, gates)`: a runnable gate is an `(outcome, CHECK, EXPECT)` tuple, and a manual gate is a plain string. Branch on `isinstance(g, str)`, not tuple length: a one-element tuple written as `("text")` is a string and indexes as `g[0]` and `g[1]`, which raises `IndexError`.
- `node(id, name, children, extra)`: `N1` is always `gate_check.py --status <child leaf files>` with `EXPECT: ALL MET`. Extra integration gates follow as `N2` and onward.
- `GATES.md` (root) must itself contain gates (`R1: --status over every node-*.md`, `R2: the campaign's measured predicate`, `R3: report exists`), or the verifier prints `no gates found` for it. Put the plan contract, tree, and status log above the `## Root gates` section.
- Multi-line CHECK output: use a `/regex/` EXPECT with `\n`, for example `/^0\n[1-9]/` for a first count of zero and a second count nonzero. A trailing `; true` keeps a zero-line `grep -c` result from failing the exit-zero requirement.
- Every CHECK runs from the verifier's cwd. State the working directory once in the contract and never write `cd` in a CHECK body. On this host `cd` inside a bash body fails silently and runs in the parent checkout.
- Use absolute paths for anything under `local://` or another repository. Keep `just`, `node`, `gh`, and `git` relative to the worktree.
- Useful oracles:
  - Unresolved PR threads: paginated GraphQL piped to `wc -l` with `EXPECT: /^0$/`.
  - No stubs: a python one-liner asserting `## Procedure` in every `SKILL.md`.
  - Render idempotent: `just render; git status --porcelain | wc -l` expecting `/^0$/`.

## Rules

- Never rewrite a ledger to satisfy the reference grammar. Under its rule 3, only a fresh approved execution may keep a box checked. A faithful conversion turns every historical `[x]` into unmet and demands one human approval each.
- Never fabricate dispatch state: `.outline/dispatch.json`, `.outline/logs/approvals`, and retroactive `OWNS:` headers for an already-returned wave are forbidden. The skill's own rule is `Never delete, reset, or fabricate state to recover`. Report the gap instead.
- Treat the ledger as an audit record: `.outline/` is typically gitignored, which makes writes cheap, not harmless. Findings belong in the report, not appended to the historical ledger.

## Traps

- A write that must be reverted on a gitignored file has no git copy to recover from. Keep the pre-write text in the session before writing, restore byte-exact, and prove it.
  ```python
  import hashlib
  sha = lambda s: hashlib.sha256(s.encode()).hexdigest()
  p.write_text(original); assert sha(p.read_text()) == sha(original)
  ```

## Verify

The report carries the tool's own verdict lines and counts. Every evidence token was re-measured against the current tree. No ledger byte changed without a byte-exact restore proof.

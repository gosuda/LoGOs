---
name: reconcile-rebuilt-lanes-with-equivalence-gate
description: "Use when a concurrent writer rebuilds or restacks branches under an active lane and the local work must be reconciled, dropped, or pushed: classify-first reconcile (content probes + patch-id cherry-mark), runtime-equivalence proof before any lane drop, additive cherry-picks for missing behavior, and local staging when a ledger-row disagreement holds all pushes."
---

When an external writer rebuilds a branch you own work on (restacks, merges, or force-pushes), never assume your lane survived and never assume it was absorbed. Reconcile by evidence, in this order.

## 1. Classify-first (before touching anything)
- Probe the LIVE remote tip for each mechanism your lane carries: name-level greps for the symbols/fields plus the semantic marker (types, error variants, doc text). Record where each mechanism lives (your commit vs upstream commit SHA).
- Cherry-mark every local commit against the remote ancestry (`git cherry` for triage, exact patch-id or `git range-diff` per candidate for proof). Classify each: ALREADY-PRESENT (drop) vs GENUINE (keep/apply).
- A cherry `+` is not proof of genuineness; range-diff `=` overrides it. A patch-id mismatch with identical semantics usually means upstream carried review fixes onto the same hunks — replaying your version would REGRESS them. Skip those.

## 2. Runtime equivalence gate before any lane drop
Content presence never proves behavior equivalence. A local lane may be dropped only when the live tip's checkout passes the lane's own behavior tests: the scoped suite plus each mechanism-pinning test (allocator/encoding semantics, refusal errors, deadline/resume behavior). Green on the target tree = equivalent, drop with the transcript as proof. Any red = GENUINE-missing behavior: bring it over (cherry-pick in chain order or reimplement against the live shape), gate, push ADDITIVELY (fetched remote tip becomes the parent's ancestor; no force).

## 3. Push discipline
- ADDITIVE push only when the freshly fetched remote tip is an ancestor of HEAD. Rewritten push only with `--force-with-lease` against the freshly fetched ref; on reject STOP and reconcile both lineages; never clobber.
- If the remote moves mid-work, rebase unpushed local commits onto the new tip once (re-run gates); a second move or a rebase conflict = STOP and report.

## 4. When a ledger-row disagreement holds pushes (gate-blocks reading)
- Hold ALL code pushes (dependency-neutral or not) if the row is project-wide and the governance text says the gate blocks until the row is corrected. Reply-only work (evidence replies, thread resolution) continues.
- Stage every fix locally: one mechanism per commit, prepared on a dedicated local branch (e.g. hold/<lane>-fixes), each with its proof (red-green mutation proof for test fixes; fmt/clippy/scoped-nextest green on the final tree).
- One owner ruling releases the hold; then load any required pre-push skill, broadcast the release, and land staged work in dependency order, anchoring rebases to the MERGED LIVE base tip (never a stale base SHA, never the fix branch itself).

## 5. Evidence wording (mandatory)
- "local merge-tree clean at the tested base/head SHAs (RC=0)" — never "the branch is mergeable-clean"; GitHub's own mergeability is reported separately as observed/UNKNOWN.
- Counts come from ONE API snapshot; rows and totals from separate calls during churn are invalid.
- A skipped project-wide check is BLOCKED, never N/A and never passed; the row's real proof command defines its measurement (e.g. `cargo tree` for dependency-graph rows, not test runs).
- Streamed progress is not a result: only a job's exit code plus its complete summary is final evidence. Interim captures are labeled interim; contradicted self-reports are corrected by finals and logged.
- A timed-out ask with an auto-selected default is NOT user consent; gated acts stay held until answered in words.

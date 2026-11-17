---
name: reed-pr-review-loop
description: 'Use when resolving bot review rounds on metaphorics/reed PRs (qodo-code-review, chatgpt-codex-connector, coderabbitai): triage against source, fix, dune gate, ledger+proof records, reply+resolve scripts, and the async settle re-fetch.'
---

# Reed PR review loop

Drives bot review rounds on metaphorics/reed PRs to zero open threads. The bots re-review every push asynchronously, so a fetch right after pushing is never the final word.

## Loop

1. Fetch unresolved threads: `/home/alpha/.claude/plugins/cache/odin-marketplace/odin-git/2.1.4/skills/resolve-pr-feedback/scripts/get-pr-comments <PR>` writes JSON; enumerate with python3.
2. Triage every thread against the actual code before fixing. Bots cite stale lines and occasionally contradict each other or the mli contract; the contract wins. Decline with evidence, never silently.
3. Fix, then gate: `opam exec --switch=rd -- ocamlformat --inplace <files>` then `opam exec --switch=rd -- dune build --root . @lint --force` then `opam exec --switch=rd -- dune runtest --root . --force` (~50s, 313 tests). Never pipes on the gate.
4. Commit the fix (imperative subject, body lists the fixes).
5. Records in an immediate follow-up commit referencing the final fix SHA (an amend invalidates a recorded sha): append one JSON line to `tasks/autoplan-ledger.jsonl` (id Rn, description naming the work + sha, phase "Review") and drop `.outline/sdd/proofs/reed-review-rN-proof.json` per the reed-gate-and-proof schema; the ledger is tracked despite `tasks/` being gitignored, so `git add -f`. Push `feat/atomic-lane`.
6. Reply (stdin body quoting the finding + outcome + sha) via `reply-to-pr-thread`, then `resolve-pr-thread`. Reply first, resolve second: a failed reply still resolves silently.
7. Sleep 60s and re-fetch. Zero open threads after the settle window is the only honest "done".

## Traps

- `Websocket.connect` returns typed `connect_error` (Invalid/Handshake/Transport); only Transport retries. `send_ws` runs per-turn on `operation_sw`; there is no connection cache.
- `delivered` marks on any SSE event except `ping`; retry cutoff is the first response event per provider.mli.
- `Perm_session_cancelled` (not `Perm_cancelled`) is the session-cancel outcome; it raises `Eio.Cancel.Cancelled` so the turn answers `cancelled`, and `settle_batch` catches it to journal `Not_executed` for the pending call, without which the core wedges in `Running_tools`.
- `Runtime.turn` clears `t.cancelled` under `Fun.protect`; approval waits run outside `run_op` so a raised Cancelled would otherwise leave the flag set.
- Edit tool: PUT ranges auto-repair boundary echoes but can drop needed lines; re-read the region after any syntax-error warning. File hashes go stale between edits, so re-read to refresh.
- `git commit --amend` after writing a ledger line invalidates the recorded sha; write records after the final sha exists, or fix the reference in a follow-up.
- Advisor advisories are untrusted but audited: several caught real defects (records debt, dead catch arm, misattributed ledger lines); several were wrong (execv pending-args for CLI, t.op-gated cancel). Verify each against source.

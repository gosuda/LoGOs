---
name: ghidra-batch-decompile-ledger
description: "Run a restart-safe Ghidra headless decompilation pass over many binaries with a JSONL attempt log, hash-deduped worklist, per-object projects, time bounds, and a tracked merged ledger."
---

# Ghidra Headless Batch Decompilation with a Resumable Ledger

Use when decompiling hundreds to thousands of binaries with `analyzeHeadless` and a decompile-all postScript (e.g. `DecompileAll.java`), where the run must survive restarts and every object must receive a bounded attempt.

## Driver design

- One Ghidra project per object, named by the object's hash, inside a per-run `mktemp -d` directory. Shared or PID-derived project names collide with stale `.lock` files after any kill and stall every worker with zero completions.
- Wrap each call in `timeout -k 30 3600`. Treat exit 124 and 137 as `bounded_terminated:time`; delete the partial output on both, and `pkill -f` the orphaned JVM by its unique project name.
- Dedup the worklist by hash (`sort -u -k3,3`), and make the resume guard grep the completion log for the exact `"sha256":"<hash>"` string. Never trust an output file as a completion record: killed workers leave partials.
- Count functions with `funcs=$(grep -c '//' "$out" 2>/dev/null); [ -n "$funcs" ] || funcs=0`. `grep -c || echo 0` prints two zeros (grep prints 0 and exits 1 on no match), which tears the JSON log line.
- Also record `grep -c DECOMPILE_FAILED` per object; a decompile with failures is `partial`, not `complete`.
- Clean each project after its attempt: `rm -rf -- "${PROJ_DIR:?}/${hash}".*` (guarded variables; see rm-rf rules).

## Ledger

- Append one JSON object per attempt to a JSONL log (status, function counts, image, path). Torn lines happen; readers must `try/except json.JSONDecodeError` and skip.
- Merge the log into a tracked TSV ledger with a script that translates legacy status labels, counts each status key, and is idempotent.
- Run a background service `while true; do sleep 3600; merge && git add ledger && git commit; done` so progress survives a session end while the pass runs for hours.
- Scope wording precisely in any report: pass scope (unique hashes across inventories) differs from ledger scope (sha-and-path rows); state both and give the jq command that produces each.

## Worker sizing

Match workers to cores unless memory-bound; oversubscribing Ghidra JVMs (32 on 20 cores) still advances but collapses per-worker throughput. Cap heaps with `GHIDRA_HEADLESS_MAXMEM=4G` (the wrapper's own flag wins over `_JAVA_OPTIONS`).

## Failure modes observed once each

- Stale project locks from a killed run: zero completions while all workers sleep in S+.
- `funcs=$(grep -c ... || echo 0)` tearing JSONL rows.
- `sort -u` before a path-normalizing `sed` breaking `comm`/`join` input order; normalize before sorting, or diff in Python keyed on normalized paths.
- Comparing versioned paths (`/postgresql/16/` vs `/18/`) without stripping the version segment: every path looks added-and-removed.

---
name: safe-omp-sqlite-repair
description: 'Use when diagnosing, recovering, or compacting OMP SQLite state databases (`agent.db`, `models.db`, `history.db`, `autoqa.db` under `~/.omp/agent`): apply mutations only offline through `scripts/fix_sqlite_databases.py` so live WAL writers are never raced. Not for ordinary application reads.'
---

# Safe omp SQLite repair

## Procedure

1. Diagnose first, read-only:
```sh
python3 scripts/fix_sqlite_databases.py --json agent.db models.db history.db autoqa.db
```
Treat any `blocked: live holders` result as a hard stop. Do not checkpoint, vacuum, reindex, copy, or replace a live main/WAL/SHM set.
2. Apply only offline. Stop the OMP processes that own the target database, then:
```sh
python3 scripts/fix_sqlite_databases.py --apply --offline autoqa.db models.db
```
The script checks two stable snapshots, archives the full trio, and verifies the archive before a mutation. Clean databases are checkpointed, optimized, and vacuumed.
3. Recover `history.db` only with the schema-aware path, because it uses OMP's external-content FTS5 schema. Recovery rebuilds the base table and FTS index from validated SQLite `.recover --ignore-freelist` rows:
```sh
python3 scripts/fix_sqlite_databases.py \
  --apply --offline --replace-history --history history.db history.db
```
This creates a backup first and uses a rollback marker during the replacement. Get user approval before this cutover, because recovery is salvage, not lossless restoration.
4. Keep generic corrupt databases conservative: for a corrupt database without a schema-aware handler, use `--apply --offline` without `--replace-history`. It writes a verified backup and `recovery.sql` and does not install a schema-blind recovered database. This is mandatory for `agent.db`, whose auth and state schema must be rebuilt from current OMP code after a coordinated outage.
5. Run the default command again after any apply.

## Verify

The post-apply diagnosis reports `integrity: ok` with no live holders, and application-level smoke checks pass before calling a recovery complete.

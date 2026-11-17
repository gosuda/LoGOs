---
name: rocksdb-checkpoint-integrity-digest
description: Use when adding or reviewing a tamper/corruption digest over a RocksDB checkpoint or engine image directory that is later reopened as a coin or state authority.
---

# RocksDB checkpoint integrity digest

A digest over only the SST files does not protect a RocksDB checkpoint. A changed `MANIFEST-*`, `CURRENT` or write-ahead log (`*.log`) can change the recovered data while every SST hash still matches.

## Rules

1. Flush every column family, and wait for the flush (`FlushOptions` with wait set to true), before `Checkpoint::create_checkpoint`. Use `log_size_for_flush = 0` if the binding exposes it. After this, no WAL in the checkpoint carries data.
2. At write time, record the path, byte length and SHA-256 of every file in the image. Exclude only `LOCK`, `LOG` and `LOG.old*`, which carry no data. Record `CURRENT`, `MANIFEST-*`, `OPTIONS-*`, `IDENTITY` and `*.log`.
3. Verify before the engine opens the image. Any recorded file that is missing or changed, or any extra unrecorded file other than the three excluded names, is corruption. Return a typed error and force a resync.
4. Opening a RocksDB copy rewrites files: it replays and deletes the WAL, rolls the MANIFEST, and adds IDENTITY, LOCK and OPTIONS. If the load path opens the image in place, open a reflink or hard-link copy in scratch instead. The verified checkpoint stays unchanged and a second load still verifies.
5. Every writer of the image must write the same digest. That includes offline converters and tools.

## Tests (each must fail with its check removed)

- Flip a byte inside a stored value in an SST: the load is refused.
- Change a byte in `MANIFEST-*`: the load is refused.
- Append to the WAL, or add a non-empty `*.log`: the load is refused.
- A second load of an untouched checkpoint passes.

## Pitfall

A skip list of "names the engine rewrites on open", observed by diffing a reopened copy, looks plausible and is wrong. It skips exactly the metadata that decides what data is recovered.

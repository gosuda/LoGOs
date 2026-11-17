---
name: twin-engine-parity-verification-traps
description: "Use when verifying byte parity between two implementations (Go/Rust twins, CLI vs wasm) while parallel workers edit the same tree."
---

# Twin-engine parity verification traps

Apply when a parent verifies worker claims of byte-identical output between two engines on a shared, concurrently edited tree.

## Build isolation
- Check `env | grep CARGO_BUILD_BUILD_DIR`. A value like `/tmp/cargo_cache/{workspace-path-hash}` is shared by every worker. Tests that use `env!("CARGO_BIN_EXE_*")` then run another worker's binary and fail at random.
- Verify with a private `CARGO_BUILD_BUILD_DIR` and `CARGO_TARGET_DIR` (for example under `~/.cache/<name>-build` and `~/.cache/<name>-rs`).
- Never compare against checked-in `bin/` binaries without checking their mtime against today's changes. Build both engines fresh.

## Shared-tree breakage
- When one worker repeatedly breaks the shared build, require snapshot development: `rsync -a --exclude .git --exclude target --exclude node_modules ./ ~/.cache/<worker>/tree/`, build and test there, copy back only owned files after `cargo check --all-targets` / `go build ./...` pass, re-sync non-owned files first.
- Clippy output changes between runs while others edit; take the final clippy result only after writers stop.

## Comparison mechanics
- Compare stdout and stderr as separate streams. `2>&1` merges interleave nondeterministically and produce false differences.
- `printf "$body"` eats `%%` (turns it into `%`). Use `printf '%b' "$body"` when probes contain Mermaid comments.
- Report as `files N, differences D` per kind and per command; include exit codes.

## Claim checking
- Worker-reported counts are claims. Re-run at least one acceptance command yourself before marking done, and say which numbers are re-run and which are reported.
- A unit test that calls an internal parser directly may skip preprocessing the CLI applies (for example removed comment spans). When a test fails but the CLI passes, check the test harness first.
- Probe semantic divergence with hand-built edge cases (keyword then comment then arguments), not only the corpus; ground the expected verdict in the upstream source.

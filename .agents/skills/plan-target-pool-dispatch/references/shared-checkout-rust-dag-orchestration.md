---
name: shared-checkout-rust-dag-orchestration
description: "Use when orchestrating many subagent owners that edit one shared Rust workspace checkout: error census, compile hygiene, dead-owner successors, rulings ledger."
---

# Shared-checkout Rust DAG orchestration

Use this when the parent coordinates 10 or more owner subagents. Each owner holds a disjoint path set in one Cargo workspace, and all owners edit the same checkout at the same time.

## Artifacts
- `owners.md`: one row per owner with its path glob. Update the row when you replace an owner, for example `node08HostD (successor; also owns ext)`.
- `run-ledger.md`: append every ruling with its time, the plan line it rests on, and the affected owners. When an owner asks for a ruling, check the ledger before you decide again.
- The contract file (`local://...-contract.md`): add a numbered revision whenever a shared interface changes. Point owners to the section; do not paraphrase it in messages.

## Error census
Run this from the workspace root. It lists unique errors and names the file that owns each one:

```
cargo check --workspace --all-targets --all-features --keep-going --message-format short 2>&1 \
  | rg '(^crates/[^:]+:\d+:\d+: error|^error: (failed|could not find|invalid))' | sort -u | cut -c1-200
```

- Without `--keep-going`, you see only the first red crate.
- The `^error: failed` branch catches manifest-load failures, which break every package at once. One cause seen in practice: `autotests = false` placed under `[dev-dependencies]`.
- For lint work, run `cargo clippy -p <crate> --all-targets --all-features -- -D warnings`, then run it again with no features.
- Background a delayed census with `sleep N; <census>` (async). Do not poll it.

## Compile-hygiene protocol
Broadcast this early, before owners begin editing. Half-applied edits keep the tree red at nearly every census.
- Change a signature together with all its call sites and tests in one sequence.
- Run `cargo check -p <crate> --all-targets --all-features` before the next change.
- Never yield while the crate is red.
- For a large refactor, build the new shape next to the old one, move the callers across, then delete the old shape.
- Put test-only hooks behind `cfg(test)` on both the definition and every caller.
- An owner that runs lint delegates must stop them until the crate compiles.

## Triage of reports
- If an owner reports a blocker in another owner's file, run the census first. The error is often already fixed and came from an edit that was in progress. Reply "fixed, re-run".
- Send each error to its path owner with the exact file:line. Do not fix it yourself unless the owner is dead.
- An owner with "zero owned errors" is still not green. Wake it again when the tree compiles.

## Dead owners (provider 400 and similar)
- A wake that fails with a provider error means the session is dead, not parked. Spawn a successor named `<name>B`, `<name>C`, and so on.
- Give the successor its path set, the predecessor's report path and `history://<predecessor>`, the ledger lines to read, the live-owner list, and the protocol.
- Tell it to continue from the preserved files and not restart.
- When several related owners die together, merge their path sets into fewer successors. One owner per crate cuts the cross-owner churn.
- For a crate with about 100 compile errors, or one that needs a module split, use a deep-tier agent.
- A parked live owner may take over a dead owner's files if you authorize it explicitly. Record the transfer in the ledger.

## Ruling pitfalls
- Before an advisory or owner changes a Cargo package filter, verify it with `cargo package -p <crate> --list --allow-dirty`. `include = ["/src"]` still ships `LICENSE.md` (license-file) and `Cargo.lock`.
- `cargo publish` ignores cargo-dist metadata. `[package.metadata.dist] dist = false` affects only dist artifacts. Check whether the publish script selects crates by the Cargo `publish` flag.
- Name one composition point for ordered extension lists. Otherwise a product variant appends items after the tail that should come last.
- When docs text and runtime text differ, the runtime part's plan line wins. Tell the docs owner to match the runtime bytes.
- A user decision that renames a path or file (for example `config.toml` to `dal.toml`) leaves literals behind in many crates. Record a mechanical sweep as a barrier item, and run it after the writers park.

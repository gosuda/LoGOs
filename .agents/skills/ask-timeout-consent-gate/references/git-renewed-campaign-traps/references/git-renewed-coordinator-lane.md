---
name: git-renewed-coordinator-lane
description: "Operate the per-repo coordinator sidecar in git-renewed: spawn contract, RUK_COORDINATOR modes, batching boundary, reparent-on-race divergence, stats proof files"
---

# git-renewed coordinator lane

Per-repo sidecar batching/serialization for commit-writing verbs (landed `9a2fef0`).

## Mechanics
- Hidden verb: `ruk git -C <repo> coordinator <repo>` binds `<repo>/.ruk/coordinator.sock` (UnixEndpoint + nonce handshake + SO_PEERCRED owner-only), opens `HostedCoordinator`, serves `Request`/`Reply` length-prefixed frames until idle TTL (`RUK_COORDINATOR_IDLE_MS`, default 5s) or SIGTERM.
- Client `cli/coordinator.rs`: `RUK_COORDINATOR=off|auto|required` (default `auto`); 50ms connect → spawn detached `ruk git coordinator <root>` via `RUK_COORDINATOR_BIN` or current_exe → wait_socket polls for a *connectable + endpoint-readable* lock body → submit `git.commit` method → on transport-phase failure fall back to direct publish (never lose a commit); post-submit failure replays same `request_id` (receipt ledger dedup) then `landed_output` check.
- Routed verbs: `commit`, `am`, `merge`, `pick`, `amend`, `stash` mints.
- The spawn MUST go through `ruk git coordinator` — bare `ruk coordinator` hits clap and dies exit-2 with nulled stderr (this bit us once).

## Batching boundary (pinned `364bcf5`)
- Ref-less submits (`ref_update: None`: stash/notes mints) DO share one publication batch — 4 concurrent → 1–2 publications.
- Ref-touching submits CANNOT batch: `can_admit` gate allows one ref-mutation per batch (`touches_refs && has_refs`), and same-branch `git commit` can't reparent without changing oid.
- Same-branch racers: winner lands, loser's `refresh_both` rebuilds args+parents+fallback CAS on fresh tip — fast-forward reparent only; amend/merge/orphan/detached refuse E_STALE. **Divergence from stock git**: git refuses on moved HEAD; we reparent. Agent-native choice.
- Stats proof: `.ruk/coordinator.stats` JSON (bursts, publications, publication_commits, requests, errors). A lane refusal (EStale for race loser) is served as an answered frame AND counted in `errors` — `requests 5, errors 1` under a pair-race is expected, not a bug.
- `Method::ALL` consistency test at `protocol.rs` must list every new lane method name or `method_table_is_consistent_and_covers_the_contract` fails 47v46-style.

## Key source sites
- `crates/ruk/src/cli/coordinator.rs` — client side: `commit_new`, `commit_via_coordinator`, `refresh_both`, `try_remote`, `remote_round` (Phase::Pre/Post classification), `spawn_server`, `wait_socket`.
- `crates/ruk-core/src/coord/per_repo.rs` — server: `cli_serve`, `Server::dispatch` (prepare_for_dispatch + submit_prepared, concurrent across connections), `burst()` + `burst_open` mutex (serializes open/install only — prepare+submit stay concurrent), `retire_burst`, `note_activity` must precede `active.fetch_sub`.
- `crates/ruk-core/src/coord/prepare.rs` — `git_commit_parts` translation into `PreparedMutation`.
- Integration tests: `crates/ruk/tests/coordinator.rs` — invoke via `ruk git --git-dir <dir> <verb>` (the `--git-dir` global is only parsed on the `git` dispatch path, never by top-level clap).

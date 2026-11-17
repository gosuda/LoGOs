---
name: git-renewed-campaign-traps
description: "Operational procedures and traps for the /home/alpha/rewrite/git-renewed campaign: write-jail paths, gitignored binaries, remote topology, diff masking, e2e harness wiring, and per-repo coordinator sidecar operations."
---

# git-renewed campaign traps

Sibling checkouts: `ruk/` (Rust, cargo + nextest), `rukie/` (Go). PR branches live on `upstream` (github.com/gosuda/ruk) for ruk — `origin` is gitlab.com/metaphorics/git-renewed and has no `feat/wave-f1-k7`. rukie PR branch is on `origin` as usual. Always `git remote -v` and `gh pr view --json headRefName,headRefOid` before pushing; lease against the real remote ref.

## Diff and status tools

- `difft` is configured as `diff.external` here: `git diff` emits folded `..` markers with NO `+`/`-` lines. Use `git diff --no-ext-diff` (or `git show`) for hunks and `--numstat` for proof a file changed. A "diff with no changed lines" is the differ, not an empty change.
- `grep -cE '^error'` exits 1 on zero matches and kills `&&` chains — run build and tests as separate commands, or `|| true`.
- `cmd | tail`/`| head` masks the tool's exit status; capture `EXIT:$?` from the command before piping, or use `set -o pipefail`.

## Verification wiring

- rukie e2e tests are `//go:build e2e`; `go test -tags e2e ./tests/e2e/` or nothing runs.
- e2e daemon binary comes from `RUK_BIN` env → `rukproc.ResolveBinary` falls back to PATH `ruk`. Point `RUK_BIN=/home/alpha/rewrite/git-renewed/ruk/target/debug/ruk` at the rebuilt binary or the test validates an old daemon.
- To prove a failure pre-existing: `git stash` the suspect change, rebuild, rerun the one test, `git stash pop`. Restored stash@{0} naming: your new stash takes index 0 and shifts existing stashes — verify `git stash list` before popping in a repo that holds campaign stashes (ruk main stash@{0} = ungated K7-17 fix, stash@{1} = r33-split, stash@{2} = wip — do NOT pop these by index during a probe).

## Ruk store layout (landed 3fe4e87)

- Registry layout is `<repo-root>/.ruk` = store dir (contains `format`, `meta`, `segments/`). `RepoInitReply.path` = repo root, not store.
- `store_pinned` descends iff `.ruk` child dir exists — handles repos named `.ruk` and root-layout legacy stores. Never detect stores by basename or by a `format` file marker (ordinary repo files can be named `format`; `FORMAT_FILE` const in store/mod.rs is crate-private).
- Entry keys = canonical store path; remove/rename must look up `canonical.join(".ruk")` while tombstoning/moving the root.

## Gates that count

- ruk AGENTS.md gates: `cargo fmt --all -- --check`, `cargo clippy --locked --workspace --all-targets -- -D warnings`, `cargo nextest --locked --workspace` (1799 tests, ~3-6 min; seal-boundary crash tests are slow, ~170s).
- rukie: `go test ./internal/...` per touched package + `-tags e2e` for e2e; `make check` runs vet with integration/e2e/perf/render tags.
- `gh pr view` body grep for head SHA: bodies here carry none — don't refresh SHAs that were never pinned.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `git-renewed-coordinator-lane` | Operate the per-repo coordinator sidecar in git-renewed: spawn contract, RUK_COORDINATO... | [git-renewed-coordinator-lane.md](references/git-renewed-coordinator-lane.md) |


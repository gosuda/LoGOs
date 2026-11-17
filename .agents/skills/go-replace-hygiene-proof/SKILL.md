---
name: go-replace-hygiene-proof
description: "Go language and module tooling playbook: verifying and cleansing workstation-specific replace directives in go.mod files with guard-test RED proofs and empty GOMODCACHE verification, and diagnosing Go build and test failures with VCS exit status 128 caused by empty home directory git markers with buildvcs quarantine procedures."
---

# Go replace-hygiene proof (fresh-checkout portable module)

Use when a go.mod carries workstation-specific `replace` targets (absolute `/home/.../go/pkg/mod/...`, `$HOME`, `~/` paths, typically left by offline reconstruction tooling) and the module must build from a fresh checkout.

## Order of operations

1. Baseline: `go build ./...` and `go test ./...` on the author machine. Record green; tests that fail here are pre-existing, not yours.
2. Guard test FIRST, prove RED before fixing:
   - Test-only package at module root is legal (`package <modulename>` with only a `_test.go` file); `go build ./...` skips it, `go test ./...` runs it.
   - Parse replace lines (single-line `replace A => B` and `replace (` block form; `strings.Fields` tokenization makes `//` comments free; use `strings.SplitSeq` on Go ≥1.24). Reject targets that are `filepath.IsAbs`, `~/`-prefixed, contain `$`, or carry the `os.UserHomeDir()` prefix.
   - Run it: MUST fail listing every offending target (exit 1) before touching go.mod.
3. Drop replaces with `go mod edit -dropreplace=<module>` (one invocation, repeated flags). Format-aware; never sed unless every directive is verifiably single-line.
4. `go mod tidy` regenerates require + go.sum from the proxy. Expect go.sum to grow: replaces for transitive-only modules and cross-major substitutions (e.g. `xxhash/v2 => xxhash v1`) vanish from the graph silently.
5. Version-drift check before declaring done: compare each dropped replace version against the require list. If the replaced version was NEWER than require and the build breaks, re-encode portably with `go get <module>@<version>`, never re-add replaces. If MVS already selects ≥ the replaced versions (common), no action.
6. Proof: `FRESH=$(mktemp -d) && env GOMODCACHE="$FRESH" go build ./... && env GOMODCACHE="$FRESH" go test -count=1 ./... && env GOMODCACHE="$FRESH" go mod verify`. Empty module cache forces every module through the proxy, the only honest fresh-checkout proof; an author-cache build proves nothing. Requires proxy reachability (check with `curl -m 6 https://proxy.golang.org/` first).
7. One atomic commit: go.mod + go.sum + guard test, one concern.

## Traps

- "Pure no-op stubs" is almost always false: offline tooling pins cache versions that differ from require (both older and newer), adds transitive-only modules, and cross-major swaps. Verify by reading, not assuming.
- Without network, tidy fails on versions absent from the local cache; fallback is encoding the replaced versions as requires and running tidy with `GOPROXY=off`; then the fresh-cache proof is impossible and the report must say so.
- `go mod verify` on a warm cache verifies nothing new; it is only meaningful inside the fresh-cache proof.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `go-vcs-128-empty-home-git-marker` | Use when Go builds or test suites fail with error obtaining VCS status: exit status 128 due to empty home .git marker | [go-vcs-128-empty-home-git-marker.md](references/go-vcs-128-home-marker/go-vcs-128-empty-home-git-marker.md) |
| `skill://go-replace-hygiene-proof/references/go-vcs-128-home-marker.md` | Diagnosing and resolving Go build or test failures with VCS status exit 128 caused by empty git markers or repository... | [skill://go-replace-hygiene-proof/references/go-vcs-128-home-marker.md](references/go-vcs-128-home-marker.md) |

---
name: landlock-write-jail-launcher
description: "Filesystem isolation, sandbox write jails, and storage safety: building and auditing Landlock write-jail launchers, isolating process writes to permitted directories, local session artifact URI path resolution, preventing tracked MEMORY_DIR git commits, preserving durable outline and plan state before rewrite passes, cargo build failure diagnosis from tmpfs inode exhaustion, unblocking stale Codex reflector stop-hook gates, and Windows extended-length verbatim path prefix normalization."
---

# Build a Landlock write-jail launcher

Wrap a program so it reads and executes everywhere but writes only where allowed. The single-layer `landrun` CLI is the verified mechanism. Union semantics were verified on 0.1.15 with Landlock ABI v5. Re-verify on upgrade.

## Mode diagnose

If a write to a home-dir carrier raises `EACCES` while `test -w` and `os.access(..., W_OK)` report writable, use this entry even without a launcher. Skip steps 1-6 and continue at step 7's diagnose bullet; do not rebuild the launcher.

## Procedure

1. Apply the union rule. The installed `landrun` release calls `RestrictPaths` once, so every rule lands in one layer. A layer grants access if any rule on the path grants it. In the 0.1.15 build, the command is `landrun`. Build the argument list like this:
   ```bash
   args=(--best-effort --unrestricted-network --rox /)
   args+=(--rw /tmp --rw "$HOME/.cache")
   ```
   - Descendants of a granted dir need no rule. `~/.cache/uv` and `~/go/pkg/mod` are already covered by grants on `~/.cache` and `~/go`. Adding them is noise.
   - `--rox /` alone breaks `> /dev/null`. `getReadOnlyExecutableRights()` is only `Execute|ReadFile|ReadDir`. Device ioctls and writes need an explicit `--rw /dev`.
   - Landlock v5 has no IPC scoping and no `RESOLVE_UNIX`, so UNIX sockets and signals are unrestricted. Daemons, D-Bus, X11, and ssh-agent need nothing extra.
2. Create granted directories before the rules bind. The installed `landrun` release has no `--ignore-missing`, so a missing path is a hard error. In the 0.1.15 build, a first `go mod download` into an absent `~/go` then fails with `EACCES`.
   ```bash
   for path in "${writable[@]}"; do
       [ -n "$path" ] || continue
       [ -e "$path" ] || mkdir -p -- "$path" 2>/dev/null ||
           printf 'cannot create %s; writes there will be denied\n' "$path" >&2
       [ -e "$path" ] && args+=(--rw "$path")
   done
   ```
   Warn and continue. Test by pointing a cache variable at a non-existent path:
   ```bash
   GOMODCACHE=$HOME/probe-absent ./jail-run.sh /bin/sh -c 'mkdir -p $HOME/probe-absent/x && echo ok'
   ```
3. Never grant a whole XDG dir to buy a cache. `~/.local/share` and `~/.local/state` hold keyrings, shell history, and agent state. Granting them to reach `uv` or `mise` hands a sandboxed session the user's secrets.
   - `ls -A ~/.local/share ~/.local/state` before granting.
   - Grant specific tool dirs: `~/.local/share/{uv,pnpm,mise}`, `~/.local/state/mise`.
   - Honour each tool's own override variable so a relocated cache stays inside the jail:
   ```bash
   "${XDG_CACHE_HOME:-$HOME/.cache}" "${CARGO_HOME:-$HOME/.cargo}" "${RUSTUP_HOME:-$HOME/.rustup}"
   "${GOPATH:-$HOME/go}" "${GOMODCACHE:-}" "${GOCACHE:-}" "${BUN_INSTALL:-$HOME/.bun}"
   "${npm_config_cache:-$HOME/.npm}" "${UV_CACHE_DIR:-}" "${PNPM_HOME:-$xdg_data/pnpm}" "${VIRTUAL_ENV:-}"
   ```
4. Keep the launcher's own directory read-only. If the launcher lives in `~/.local/bin`, that dir must never be writable, or a sandboxed session rewrites its own jail. Granting `~/.local/share` does not leak `~/.local/bin`. Prove it rather than assume it.
   - `uv tool install` produces a hard error, exit 2. Redirect with `UV_TOOL_BIN_DIR=<writable>`.
   - `uv python install` produces a warning, exit 0. Use `--no-bin`.
   - `go env -w` cannot persist. Export the variable, or set `GOENV=$HOME/.cache/go/env`.
   The `UV_TOOL_BIN_DIR` option is absent from `--help` in the installed `uv`, documented online, and honoured.
5. Forward the environment. `landrun` passes no environment unless each key is named. Without this the child loses `PATH`, `HOME`, `TERM`, and every API key.
   ```bash
   while IFS= read -r -d '' entry; do args+=(--env "${entry%%=*}"); done < <(env -0)
   ```
   - Forward keys only. Values with spaces or newlines survive because `landrun` re-reads each with `os.LookupEnv`.
   - Put `--` before the target program, or urfave/cli eats its flags.
6. Generate the verification harness from the launcher, never by hand. Replace only the exec target:
   ```bash
   sed 's#^exec "$landrun_bin" "${args[@]}" -- "$target_bin" "$@"$#exec "$landrun_bin" "${args[@]}" -- "$@"#' launcher > /tmp/jr.sh
   chmod 755 /tmp/jr.sh
   ```
   Dump the resolved rule set without running the target by rewriting the exec line to `printf '%s\n' "${args[@]}"`.
7. Prove both directions against paths that do not already exist so success is unambiguous. In mode diagnose, use the entry above and skip steps 1-6.
   - Diagnose one observed mismatch by proving `Path.write_text`, `open`, `cp`, and the Write tool each raise `EACCES`; confirm `lsattr` and `getfacl` are clean and the owner is the user, then stop probing. Classify the failure as a harness write-root or Landlock jail, not a filesystem ACL: `os.access` checks mode bits and lies here; neither it nor `test -w` proves write access under a Landlock or sandbox allowlist. Do not chmod, chown, or sudo. Name the staged apply copy (for example `~/.omp/agent/codex-AGENTS.md.<version>`) as the handoff, leave the live file untouched until a process outside the jail copies it, and mark sibling denied trees blocked the same way.

   - Every sensitive path is denied: the launcher's own dir, `~/.ssh`, `~/.config`, rc files, keyring and shell-history dirs, bare `$HOME`. Compare `md5sum` before and after for files that already exist.
   - Every intended grant works with a real package download or build, not a `touch`. Pick a dependency verified absent from the cache first.
   - Reads still work everywhere.

## Traps

- Discovery cannot expose the missing-grant bug, because every path a probe finds already exists. A non-existent cache path is the only honest test.
- Hand-writing a `landrun` command to test the policy drifts from what ships. Always derive the harness from the launcher.
- A sandboxed session that can write the launcher's directory can rewrite its own jail.
- If a later session can write the path, the jail moved. Apply the staged copy and run the carrier check; both carriers must report green.
- `os.access` checks mode bits and lies here; `test -w` and `os.access` are not proof of write access under a Landlock or sandbox allowlist.


## Verify

- `env` inside the jail differs from the parent only by the `_` variable that bash sets per-command.
- Every intended grant writes successfully, and every sensitive path is denied.
- The launcher file is unchanged after the test.
- In diagnose mode, the staged apply copy is named in the report and the live file is unchanged until an out-of-jail process applies it.


## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | Absorbed Trigger | Reference Link |
|---|---|---|
| `skill://landlock-write-jail-launcher/references/local-artifact-path-resolution.md` | "Resolve local:// artifacts within the active omp session without cross-session searches, unsafe cleanup, or truncate... | [skill://landlock-write-jail-launcher/references/local-artifact-path-resolution.md](references/local-artifact-path-resolution.md) |
| `skill://landlock-write-jail-launcher/references/memory-dir-tracked-path-guard.md` | 'Use when a memory skill must refuse a MEMORY_DIR that git would track without blocking the gitignored default under ... | [skill://landlock-write-jail-launcher/references/memory-dir-tracked-path-guard.md](references/memory-dir-tracked-path-guard.md) |
| `skill://landlock-write-jail-launcher/references/preserve-outline-state-before-rewrite.md` | "Use when writing .outline/audit/queue.json or other durable .outline state that may already hold a prior campaign's ... | [skill://landlock-write-jail-launcher/references/preserve-outline-state-before-rewrite.md](references/preserve-outline-state-before-rewrite.md) |
| `skill://landlock-write-jail-launcher/references/tmp-inode-exhaustion-cargo-builds.md` | "Use when cargo, rustc, sort, or tests fail with \"No space left on device\" or \"cannot create temporary file\" whil... | [skill://landlock-write-jail-launcher/references/tmp-inode-exhaustion-cargo-builds.md](references/tmp-inode-exhaustion-cargo-builds.md) |
| `skill://landlock-write-jail-launcher/references/unblock-codex-reflector-stop-gate.md` | 'Use when the ODIN codex-reflector Stop hook re-blocks with exit 2 on deleted scratch files, oracle-faithful files, o... | [skill://landlock-write-jail-launcher/references/unblock-codex-reflector-stop-gate.md](references/unblock-codex-reflector-stop-gate.md) |
| `skill://landlock-write-jail-launcher/references/windows-realpath-verbatim-prefix.md` | "Use when Node path comparisons silently fail on Windows CI: realpathSync returns \\\\?\\ verbatim-prefixed paths and... | [skill://landlock-write-jail-launcher/references/windows-realpath-verbatim-prefix.md](references/windows-realpath-verbatim-prefix.md) |

---
name: verify-codex-agent-role-files
description: 'Use when adding, renaming, or editing role files in `~/.codex/agents/*.toml`, or editing the `[agents.*]` block in `~/.codex/config.toml`. Proves the files actually load, because Codex warns and ignores bad keys instead of erroring.'
---

# Verify Codex agent role files load

Codex CLI parses role files with serde `deny_unknown_fields`. On failure it warns and disables the agent, but it does not error. `python3 -c "import tomllib"` only proves the TOML is well-formed. A valid-TOML unknown key still kills the agent.

## Procedure

1. Negative control. Prove the warning fires before trusting any real check:
   ```bash
   rm -rf /tmp/chome && mkdir -p /tmp/chome/agents
   cp ~/.codex/agents/*.toml /tmp/chome/agents/
   sed -n '/^# Agents/,/^# TUI/p' ~/.codex/config.toml | head -n -2 > /tmp/chome/config.toml
   printf '\n[agents.badrole]\nconfig_file = "./agents/badrole.toml"\n' >> /tmp/chome/config.toml
   cat > /tmp/chome/agents/badrole.toml <<'EOF'
   name = "badrole"
   description = "probe"
   totally_bogus_key = true
   developer_instructions = """
   probe
   """
   EOF
   mkdir -p /tmp/codex-probe
   CODEX_HOME=/tmp/chome timeout 90 codex exec --skip-git-repo-check 'x' 2>&1 | grep -i 'malformed agent role'
   ```
   The output must contain the malformed-agent-role warning. If it does not, the probe is broken. Fix it before trusting step 2.
2. Real check. Run the same probe with the real role files and expect silence:
   ```bash
   cd /tmp/codex-probe
   CODEX_HOME=/tmp/chome timeout 90 codex exec --skip-git-repo-check 'x' 2>&1 | grep -i 'malformed agent role\|unknown field'
   ```
   Zero output means every role file passed `deny_unknown_fields`. A usage-limit or auth error is not a failure of this check. Reaching the session banner already proves the load succeeded.
3. Clean up:
   ```bash
   rm -rf /tmp/chome /tmp/codex-probe
   ```
4. Roster consistency, run alongside:
   ```bash
   cd ~/.codex
   fd -e toml . agents | wc -l
   grep -c '^\[agents\.' config.toml
   grep -oP '^\[agents\.\K[a-z_-]+(?=\])' config.toml | sort > /tmp/reg.txt
   grep -hoP '^name = "\K[a-z_-]+(?=")' agents/*.toml | sort > /tmp/names.txt
   diff /tmp/reg.txt /tmp/names.txt
   grep -oP '(?<=config_file = "\./)[^"]+' config.toml | while read -r p; do test -f "$p" || echo "MISSING: $p"; done
   ```
   Use `grep -oP`, not a BRE `\(.*\)` group. The BRE form silently matches nothing and the existence loop then reports a false all-clear.
5. Publish. `~/.codex` is a git repo whose working branch is not `main`. Read the branch before pushing:
   ```bash
   git rev-parse --abbrev-ref HEAD
   git rev-parse --abbrev-ref --symbolic-full-name '@{u}'
   ```
   Push that branch by name. A blanket `git push origin main` pushes an unrelated ref and publishes nothing.
6. Rename note. When a commit carries both `git mv` renames and heavy content edits to the same files, git's default rename detection may show add+delete. History is intact. Confirm with `git diff --find-renames=30% --stat` rather than splitting the commit.

## Traps

- `codex doctor --all` reports `config.toml parse ok` with 0 fail even when a role file is broken. It never inspects role files.
- A broken role silently vanishes from the roster. Nothing fails loudly.
- Running `codex exec` from any directory makes Codex append a `[projects."<path>"]` entry to `~/.codex/config.toml`. After probing, run `git diff -- config.toml` and cut the probe's own entry. Confirm every remaining hunk sits inside the `[agents.*]` block. Trust entries for directories never touched belong to another live Codex session. Leave them. Do not commit them. Do not revert them.
- The profile `name` is not validated at load time. A bogus `:no-such-profile` draws no warning. Profile resolution happens at spawn, so it cannot be proven without an API-consuming agent spawn. Say so rather than claiming it verified.

## Verify

- The negative control prints the malformed-agent-role warning.
- The real check prints no `malformed agent role` or `unknown field`.
- `config.toml` `[agents.*` count matches the number of `.toml` files.
- The `config.toml` registration keys match the `name` fields.
- Every `config_file` path exists.

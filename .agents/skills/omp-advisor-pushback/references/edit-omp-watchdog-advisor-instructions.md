---
name: edit-omp-watchdog-advisor-instructions
description: 'Use when editing the shared instructions or advisor roster in an omp `WATCHDOG.yml`, where a schema-invalid file makes the roster silently disappear. Not for the task-family agent roster: use omp-task-family-agents.'
---

# Edit omp watchdog advisor instructions

`discoverAdvisorConfigs` logs and skips a malformed or schema-invalid `WATCHDOG.yml` instead of throwing. A bad edit does not crash the session. The whole advisor roster silently disappears, so a parse check is not proof.

## Procedure

1. Read `WATCHDOG.yml` fresh. The file is harness-managed and may have drifted from memory or docs. Treat any recorded byte-for-byte invariant as a claim to re-check, not a fact.
2. Edit only the `instructions` line or block, and leave the roster byte-identical unless the ask names it. Use `edit` with a `SWAP` on the instructions line rather than a full-file `write`.
3. Prefer a `|-` literal block scalar for hand editing. Expect it to flip: `serializeWatchdogConfig` emits a double-quoted scalar (not `|`) whenever any instruction line has leading whitespace. Then `/advisor configure` rewrites the block on the next save, which is harmless: do not fight it.
4. Verify with the real loader. Roster names, models, and the advisor count must be unchanged, and `sharedInstructions` length must be non-zero and match the file's instructions length:

```bash
bun -e '
const m = await import("<oh-my-pi>/packages/coding-agent/src/advisor/config.ts");
const doc = await m.loadWatchdogConfigFile("/home/alpha/.omp/agent/WATCHDOG.yml");
console.log("advisors:", doc.advisors.map(a=>`${a.name}${a.model?"="+a.model:""}`).join(" | "));
const d = await m.discoverAdvisorConfigs(process.cwd(), "/home/alpha/.omp/agent");
console.log("discovered:", d.advisors.map(a=>a.name).join(", "), "| shared chars:", d.sharedInstructions?.length ?? 0);
'
```

5. If the oh-my-pi source tree is unavailable, fall back to `Bun.YAML.parse` plus explicit assertions on names, models, and required content markers. This is weaker because it skips the arktype schema.

## Contract

- Schema from `packages/coding-agent/src/advisor/config.ts`:

```yaml
instructions: <string>          # shared baseline, appended to the base advisor prompt
advisors:
  - name: <string>              # required
    model: <string>             # optional; comma list = fallback chain
    tools: [<string>]           # optional; omitted = read/grep/glob
    instructions: <string>      # optional per-advisor specialization
    enabled: <bool>             # optional, default true
```

- The user-scope file lives at `~/.omp/agent/WATCHDOG.yml`, and project files merge on top keyed by slugified advisor name. Top-level `instructions` from every level concatenate.

## Do not duplicate the base prompt

- Shared `instructions` is appended to `src/prompts/advisor/system.md`. It already defines silence-by-default, one `advise` per update, no-repeat, evidence discipline (cite only inspected transcript and tool output), the `nit`/`concern`/`blocker` severities, `never police scope or ambition`, and `never raise backwards compatibility unread`.
- Restating any of it is pure token cost. Write only what the base prompt does not say: persona or voice, review method, extra dimensions, output language.
- Read that file before writing new doctrine, because it changes upstream.

## Traps

- Discovery silently skips a malformed file, so an unchanged-looking session is not evidence of a good edit. Verify with the loader after every edit.
- An empty roster or `0` shared chars in the loader output means discovery rejected the file. Fix the schema defect rather than the loader.

## Verify

The loader prints the unchanged roster with models and a non-zero shared char count matching the file's instructions length.

---
name: dedup-watchdog-against-agents-md
description: "Use when pruning or deduplicating omp WATCHDOG.yml advisor instructions against AGENTS.md, or checking them for ASD-STE100 limits."
---

# Dedup WATCHDOG.yml against AGENTS.md

## Fact

The advisor receives the same project context files as the main agent. In oh-my-pi, `sdk.ts` calls `formatAdvisorContextPrompt(contextFiles)` and passes the result to the advisor. So `~/.omp/agent/AGENTS.md` already reaches every advisor. The base prompt `packages/coding-agent/src/prompts/advisor/system.md` also reaches every advisor.

## Procedure

1. Read `WATCHDOG.yml`, `AGENTS.md`, and the base advisor prompt.
2. Build a table with one row for each WATCHDOG rule. Name the matching AGENTS.md or base-prompt line. When the match exists, delete the rule from WATCHDOG.
3. Keep the parts that only WATCHDOG has: persona voice, persona-specific checks, severity mapping, and output rules.
4. Report that the deleted rules now depend on AGENTS.md being loaded.
5. Edit only the `instructions` block. Keep the advisor roster byte-identical.
6. Verify with the real loader and the STE checks:

```bash
bun -e '
const m = await import("/home/alpha/codexify/oh-my-pi/packages/coding-agent/src/advisor/config.ts");
const doc = await m.loadWatchdogConfigFile("/home/alpha/.omp/agent/WATCHDOG.yml");
console.log("advisors:", doc.advisors.map(a=>`${a.name}${a.model?"="+a.model:""}`).join(" | "));
const d = await m.discoverAdvisorConfigs(process.cwd(), "/home/alpha/.omp/agent");
const t = doc.instructions;
console.log("shared:", d.sharedInstructions?.length ?? 0, "| file:", t.length);
const s = t.replace(/\n\s*/g," ").split(/(?<=[.:])\s+(?=[A-Z0-9-])/).map(x=>[x.split(/\s+/).filter(Boolean).length,x]).filter(([n])=>n>20);
console.log("semicolons:", (t.match(/;/g)||[]).length, "| em-dashes:", (t.match(/[\u2014\u2013]/g)||[]).length, "| sentences>20w:", JSON.stringify(s));
'
```

Done when the roster and models are unchanged, `shared` equals `file` and is non-zero, and the output shows zero semicolons, zero em-dashes, and no sentence over 20 words.

## User preferences seen

- The advisor persona is Linus Torvalds (Extended) only. No other personas.
- Do not add a "never break userspace" lens.
- Advisor output uses ASD-STE100 ONLY, with word limits: 20 per instruction, 25 per description, 60 per advise, 100 per blocker.

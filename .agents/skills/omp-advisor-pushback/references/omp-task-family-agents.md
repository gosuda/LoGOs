---
name: omp-task-family-agents
description: 'Use when authoring, renaming, or re-tiering oh-my-pi task-family workers under ~/.omp/agent/agents on the task ladder: models, spawns, overrides, identity prose, and rename cutovers. Not for the advisor roster: use edit-omp-watchdog-advisor-instructions.'
---

# Author omp task-family agents

Agents register by file presence under `agents/` and hot-load the same session. There is no positive registry in `config.yml`, only a denylist plus `task.agentModelOverrides`.

## Ladder

| Agent | Frontmatter model | Spawns | Role |
|-------|-------------------|--------|------|
| `task_fast` | `pi/commit` | scout, librarian | Mechanical, narrow, well-defined |
| `task_budget` | `pi/smol` | `*` | Near-`task` quality, lower cost |
| `task` | `pi/task` | `*` | Default multi-step |
| `task_deep` | `pi/slow:xhigh` | `*` | Careful per-step depth |
| `task_ultra` | `pi/slow:xhigh` only | `*` | Expansive, cross-subsystem |

- Runtime overrides live in `config.yml` under `task.agentModelOverrides`.
- `task_deep`: `pi/slow:xhigh,pi/plan:high`.
- `task_ultra`: fugu-ultra/fable chain, while frontmatter stays `pi/slow:xhigh`. This drift is intentional as currently configured. Do not promote the override into frontmatter unless the user asks.
- Prefer no overrides for `task_fast` and `task_budget` when frontmatter is enough.

## File template

1. YAML frontmatter: `name` (must equal the filename stem), `description` (routing plus when not to use), `spawns`, and a `model` list.
2. Worker archetype: omit `tools:` and carry no `output:` or free-form return.
3. Body order: isolation notice, identity naming the full ladder, full tool access, hyperfocus, then the `<directives>` block.
4. Keep directives byte-consistent with the family, and change only identity plus any tier-specific first directive.
5. No model or vendor tokens in description or body: those belong only in `model:` frontmatter.

## Identity prose

- Every family agent names the full ladder `task_fast` to `task_budget` to `task` to `task_deep` to `task_ultra`.
- Mechanical or narrow work routes to `task_fast`.
- Cheap multi-step work near task quality routes to `task_budget`.
- Standard work routes to `task`.
- Depth or ambiguity routes to `task_deep`.
- Breadth or work that resists decomposition routes to `task_ultra`.

## Tier split

- `task_budget` is a near-byte clone of `task.md` with the same assignment-completeness floor and `spawns: "*"`. Only identity and `pi/smol` differ.
- `task_fast` is the mechanical quick-shaped worker with limited spawns. Complex work points at `task_budget` or `task`.

## Procedure

1. Write the new `agents/<name>.md`, or rewrite and rename the stem.
2. Update family cross-references and the full-ladder identity on siblings.
3. Rename matching `task.agentModelOverrides` keys, leaving values unchanged unless requested.
4. Default to a hard cutover: delete the old agent files and add no stub aliases unless the user asks for shims.
5. Grep for old whole-word names, and rewrite live inventories, skills, and memories only as scoped by the user. Historical rewrite is opt-in.

## Verify

- `name` equals the filename stem, workers carry no `tools:`, and zero `pi/*` or vendor tokens appear outside `model:`.
- After a cutover the old-name grep prints zero, and override keys match the new stems.

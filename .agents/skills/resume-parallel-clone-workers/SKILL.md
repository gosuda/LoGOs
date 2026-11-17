---
name: resume-parallel-clone-workers
description: "Use when orchestrating many subagents in per-agent git clones, when a session dies mid-campaign, or when agents stop on provider rate limits"
---

# Resume parallel clone workers

## Survey after a session death or mass stop
1. `read proc://` to see which agents are live. Agent names get a `-2` suffix on respawn; broadcast the new address map with `write agent://all` immediately.
2. For each scratch dir: `git -C <dir>/repo status --short | wc -l`, `log --oneline -1`, patches count, `.git/rebase-merge` presence. One loop prints all of it.
3. Respawn one fresh agent per lost slice with a resume brief: read STATUS.md, status, log, uncommitted diff first; keep finished commits; continue only remaining work; name the integration owner to message with patch paths.

## Provider rate limits
- `resource_exhausted ... free model rate limit ... reset at HH:MM` stops most agents at once; clones survive, uncommitted edits stay in place.
- Set a background `sleep` timer to the reset time instead of polling.
- Per-call `model` on `task` may be disabled (`task.perCallModel: off`); switching the subagent model means changing the `task` model role (cfg write needs user approval). Find exact ids with `omp models | grep -i <name>`.

## False contamination alarms
- An agent reporting ~50 "foreign" files in its clone is usually its own `cargo fmt --all` reformatting a non-fmt-clean base. Check `git diff -w --stat` before blaming a sibling.
- Brief every agent: never run `cargo fmt --all` in fix mode on a non-fmt-clean base; rustfmt touched files only; explicit-path `git add`, never `-A`.

## Landing
- Apply finished patch series on main with `git am -3`; rerun the cheapest relevant gate plus `contract-index -- --check` before moving on.
- When main moves, message every integration owner the new base sha so later rebases target it.

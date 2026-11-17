---
name: omp-agent-broadcast-wakes-idle-agents
description: "Use before writing to agent://all in omp: the broadcast wakes idle or finished subagents, which can resume work in shared worktrees."
---

# Broadcast to agent://all wakes idle agents

## Fact
`write agent://all` sends the message to every registered agent, including those that are idle after they completed or hit their request budget. The tool output lists them as `woken`. A woken agent starts a new turn with its old context and its old brief. It can then resume edits, cherry-picks or commits in a worktree that a newer agent now owns.

## Procedure
1. Before you broadcast, read `proc://` and list the registered agents.
2. Kill each idle agent that is finished or replaced: `write proc://<id>/kill`, with no content.
3. If only some agents need the notice, write `agent://<name>` to each one instead of using `agent://all`.
4. If an agent was woken by mistake, kill it at once. Then check each worktree it owned: `git -C <wt> rev-parse --short HEAD`, `git -C <wt> status --short`, and that `.git/CHERRY_PICK_HEAD` and `.git/rebase-merge` do not exist.

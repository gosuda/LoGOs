---
name: port-diverged-series-onto-stack
description: Use when a patch series built on a sibling branch must land on a different integration stack whose base is not its ancestor (git am conflicts on patch 0001).
---

# Port a diverged series onto a stack

Use this when a series (writer line) and an integration stack share an old merge base but not the series base, so `git am -3` conflicts from the first patch.

## Steps

1. Find the real fork point: `git merge-base <series-tip> <stack-tip>`. Do not trust the base the series author names; it can be a sibling line the stack already carries.
2. Map the base commits between the fork point and the series base against the stack:
   - Match by `git patch-id --stable` first. A subject match alone does not show the content is the same.
   - `git range-diff` pairs commits by order. It is not a content check when the two lines order their commits differently.
   - Classify each base commit as equivalent, superseded, or missing.
3. Choose where the series lands from its dependency order, not from phase numbers. If the series puts its rewrites after commits that the stack orders later, land the series on the stack tip. Do not reorder dozens of stack commits.
4. Write an ownership merge rule before you resolve any conflict. Example: the series wins its storage layout, tail and read path; the stack wins the budget and CPU hooks that later stack commits depend on. Taking either side whole drops behavior the other side needs.
5. Port in the series' own commit order wherever its commits form a dependency chain. Grouping by concern breaks the build when out-of-order. Squash neighbors into concern commits only at the end, and only where every commit still builds.
6. Gate per commit with a build and the owning tests. AGENTS-style rules require tests to pass before each commit; `cargo check` alone does not meet that. Run the full gate list once at the tip, then move the stack branch.
7. Fold later commits from the series and from follow-up agents in with `git commit --fixup` and a non-interactive autosquash (`GIT_SEQUENCE_EDITOR=true git rebase -i --autosquash <base>`).

## Traps seen

- Cargo run from outside the workspace builds the wrong checkout. Always pass `--manifest-path` and a private `CARGO_TARGET_DIR` for each clone.
- One agent's `pkill -f cargo` kills every agent's build on the host. Stop only your own processes, by PID, and rerun any gate whose log has no final result line.
- A merge that replays 40 patches through hand-resolved conflicts takes hours. A port agent stops early unless its brief says long work is expected. Keep a resumable status file (concern, commit sha, carried subjects, gate lines) after each commit.

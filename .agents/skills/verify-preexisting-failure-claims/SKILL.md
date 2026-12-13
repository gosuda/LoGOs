---
name: verify-preexisting-failure-claims
description: "Use when a subagent or you call a failing gate pre-existing, identical on HEAD, or a baseline failure in a stacked or replayed branch"
---

# Verify pre-existing failure claims

In stacked or replayed work, "pre-existing" often means "also fails on my own branch tip". That proves nothing about the integration base.

## Procedure
1. Name the base: the commit the work will land on (main HEAD), not the agent's HEAD, the stack tip, or the candidate it was built from.
2. Run the exact same command there, in a scratch clone, with the same env. Quote the output line and the exit code.
3. If the base passes, the failure belongs to the work. Find the commit that introduced it with `git log --oneline <base>..<tip> -- <failing path>`, or with `git bisect run <cmd>`.
4. Route the fix to that commit's owner: revert the unintended change, or update the generated record with the repo's own tool and rerun the full check (not only a fast identity check).
5. Only when the base also fails may the report say pre-existing, with both output lines beside the claim.

## Pitfalls
- Subagent reports that a failure is "identical on HEAD" usually mean the candidate's HEAD. Check before repeating them.
- Generated inventories (model hashes, evidence indexes) drift when a commit edits the source without regenerating. The commit that touched the source is the cause.
- Delete the scratch clone afterwards.

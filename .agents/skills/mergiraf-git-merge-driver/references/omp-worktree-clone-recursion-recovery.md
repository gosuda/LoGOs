---
name: omp-worktree-clone-recursion-recovery
description: "Use when omp rewrites git worktree add into a clone that recurses through nested worktrees, times out, or leaves no .git marker."
---

# Recover a recursive worktree clone

Observed in loGos with worktrees under `.outline/worktree/`: the omp bash rewriter routed `git worktree add --detach` through its clone CLI. The destination contained parent build artifacts and recursively nested sibling worktrees. Creation timed out; `.git` and Git registration were absent. `git -C <destination>` silently discovered the parent repository.

## Preserve first
Anchor: Richard Feynman, Tony Hoare

Stop the affected writer. Preserve changed source and a patch against the assigned base outside the failed copy. Do not trust an empty diff: check `git -C <destination> rev-parse --show-toplevel HEAD` and the destination's `.git` marker. Do not delete copies, prune registration, reset the parent, or assume a timeout completed checkout.

## Create a fresh native worktree
Anchor: Tony Hoare, Dieter Rams

In the observed installed version, `--no-checkout` makes the bash rewriter leave the operation to real Git. Use a fresh destination and the required repository-local worktree convention:

```sh
git -C "$repo" worktree add --detach --no-checkout "$fresh" "$base"
git -C "$fresh" checkout --detach "$base"
git -C "$fresh" rev-parse --show-toplevel HEAD
```

This completed in 3.08 seconds in the incident. Verify the root and base before applying the preserved patch. Compare the recovered source with its saved copy. Do not reuse the incomplete clone path or change harness settings without approval.

## Verify separately
Anchor: Richard Feynman, John Carmack

Worktree recovery proves file preservation, not patch correctness. Run the assigned behavioral gate in the valid worktree. Leave stale copies untouched until their ownership and removal are approved.

Do not claim native registration ordering from JavaScript wrapper code: whether registration was deferred or rolled back was not established. If a future version also rewrites `--no-checkout`, stop and inspect the installed implementation instead of repeating recursive copies.

---
name: blocked-protected-main-push-recovery
description: 'Use when a user-authorized protected-main force-with-lease rewrite is blocked by the coding-agent push guard: rebuild the stack, prove tree equivalence, publish to a non-protected branch, and report the exact main mismatch. Not for a push the user never authorized.'
---

# Recover a blocked protected-main push

The harness push guard blocks a force push to a protected branch even when the user authorized the rewrite. Never bypass the guard and never claim origin/main was updated when it was not.

## Procedure

1. Verify the target state before any recovery with `git status --short`, `git branch --show-current`, `git rev-parse HEAD`, and `git rev-parse origin/main`.
2. Create a safety branch for the old tip before any rewrite.
3. Rebuild the stack from the last green base: check the base out detached. Cherry-pick dependent test and source commits with `--no-commit` and commit them together, then cherry-pick descendant commits in order.
4. Run the repository-native full gate after the rebuild.
5. Prove the rewritten tree is byte-equivalent to the previously verified tree: `git diff --quiet <old-tip> <new-tip>` and an empty `git diff --stat <old-tip> <new-tip>`.
6. Move the intended local branch ref to the verified new tip and check it out.
7. Try the authorized `git push --force-with-lease` to protected main once. If the harness blocks it, stop that path.
8. Push the verified HEAD to a non-protected branch such as `origin/<stack-name>`, and with `commit-push-current` also to `origin/<current-branch>`.
9. Re-check remote and local hashes.
10. Report plainly: the rewritten branch and hash, the protected main hash that remains unchanged, the tree-equivalence evidence, and the verification command with its results.

## Rules

- Never treat a TDD red intermediate commit as acceptable once it is committed and published. Tests and their matching implementation belong in one independently green commit.
- Never rerun a full review loop over byte-identical trees unless the user explicitly asks.
- Never claim the worktree is clean from omitted command output. Run `git status --short` and read its output.

## Verify

`git ls-remote origin refs/heads/main` still shows the unchanged protected-main hash while the published non-protected branch holds the verified new tip. The tree-equivalence diff between old and new tips is empty.

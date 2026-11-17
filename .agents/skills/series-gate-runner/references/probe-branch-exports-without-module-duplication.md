---
name: probe-branch-exports-without-module-duplication
description: 'Use when a branch-only export probe mixes bare-specifier and relative-source imports through symlinked node_modules. Prove module identity before trusting the result. Not for running repository gates in another checkout. Use verify-in-hermetic-checkout-without-stale-builds.'
---

# Probe branch exports without module duplication

A shared workspace dependency tree can resolve bare imports into the main checkout while relative imports resolve into the probe worktree.
New exports then appear undefined, and module state is written to one instance but read from another.

## Procedure
1. Identify imports that mix package specifiers with direct source paths. A workspace `node_modules/@scope/pkg` symlink may point into the main checkout rather than the branch under test.
2. Prove instance identity before trusting any surprising result:

```ts
import * as pkg from "@scope/pkg";
import { thing } from "./packages/pkg/src/x.ts";
console.log("same instance?", pkg.thing === thing);
```

3. Treat `false`, or `typeof pkg.newExport !== "function"` despite a source export, as evidence of a stale copy. The result is an artifact, not a finding.
4. Require a clean real checkout before switching branches. Confirm `git status --porcelain` is empty and record the original branch and SHA.
5. Run the probe on a temporary branch in that checkout, where specifiers resolve consistently. The following example starts and ends on `main`:

```bash
git switch -c tmp/probe main
for b in feat/a feat/b feat/c; do git merge -q --no-edit "$b"; done
bun -e '<probe script>'
git switch -q main && git branch -D tmp/probe
```

6. Remove any scratch worktree with `git worktree remove --force` and remove the temporary probe branch. Confirm the original branch and SHA are restored.

## Rules
- Never symlink shared `node_modules` into a workspace worktree when the probe reads package sources. Bare and relative imports can select different source graphs.
- Copying a gitignored prebuilt binary addon is fine. It is a build artifact, not a source graph.
- Treat a surprising probe result as a probe defect until proven otherwise. Check module identity before reporting it.
- A scratch worktree remains correct for the repository's own test and build commands when they resolve through the workspace properly.
- This trap concerns ad-hoc scripts mixing bare specifiers with relative source imports. It does not invalidate every worktree-based check.

## Traps
- A mapped keybinding can appear unmapped when the probe reads a different registry instance. Prove identity before filing a defect.
- A branch switch without a clean tree can disturb existing work. Meet the clean-tree prerequisite before using the example.

## Verify
The identity check reports one instance, and the probe exercises branch code through consistent resolution.
The checkout returns to its original branch and SHA without a leftover probe worktree or branch.

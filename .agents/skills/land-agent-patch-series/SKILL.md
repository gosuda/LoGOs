---
name: land-agent-patch-series
description: "Use when landing a patch series a subagent built in its own clone onto main: verify tree identity, gate it yourself, then apply."
---

# Land a subagent's patch series

A subagent's "gates green" is a claim. Land only what you gated yourself, on a tree you proved identical to the agent's tip.

## Procedure

1. Get the exported patches (`git format-patch <base>..<tip>`) and the agent's tip sha.
2. Make a separate landing worktree from the exact base. Never gate in the agent's clone or in main:
   `git worktree add --detach .outline/worktree/<name> <base>` then `git -C <wt> am -3 <patches>/*.patch`.
3. Prove identity: `git -C <wt> rev-parse 'HEAD^{tree}'` must equal `git -C <agent-clone> rev-parse 'HEAD^{tree}'`. A mismatch means the export is stale; re-export first.
4. Run every gate from one script into one log, with a private target dir. Record each gate's rc and a summary line. Do not stop at the first failure:

   ```bash
   #!/usr/bin/env bash
   set -euo pipefail
   trap 'echo "gate script exit $?" >>"$log"' EXIT INT TERM
   gate() {
     local name=$1; shift; local out=$dir/$name.log; local rc=0
     (cd "$wt" && "$@") >"$out" 2>&1 || rc=$?
     { printf '%s rc=%s :: ' "$name" "$rc"
       { grep -E '^test result|^==> (ok|FAILED)|Complete -|^error|Finished' "$out" || true; } \
         | sort | uniq -c | tr '\n' ' '; echo; } >>"$log"
   }
   ```

   The `|| true` around grep is required. Under `pipefail`, a gate with no matching line (for example `cargo check`) would otherwise end the script.
5. Run long gates with no deadline (`timeout: 0`). Run a proofs or Kani gate alone, with no other cargo build in the same tree, because cargo file locks make proof jobs fail.
6. When every gate shows `rc=0`, apply the same patches to main with `git am -3`, then re-check main's tree hash against the landing worktree.
7. If the series changes after gating (a late defect fix), re-export, rebuild the landing worktree, and re-run every gate. Proof results carry over only if no proof or model file changed; state that explicitly.

## Before landing a commit that touches consensus undo or disconnect

Read the disconnect path, not just the connect path. Example defect caught this way: an undo record stored a BIP30-overwritten coin as a restore, but disconnect pushed restores only when the vout was absent. The block's own new output still held that vout, so the old coin was lost. The existing test checked only that the undo record held the restore. A correct test connects, disconnects through the real path, and compares the stored coin with the prior record byte for byte.

## Subagent handling

- Scout agents have no shell. To let them read a git branch, export it first: `git -C <repo> archive <branch> | tar -x -C <dir>`. Have them write reports to `local://`.
- Brief every agent with absolute paths for every edit, and forbid commands in the main checkout. Relative paths have landed edits in main.
- Never let an agent run `pkill -f cargo`, because it kills every agent's builds.

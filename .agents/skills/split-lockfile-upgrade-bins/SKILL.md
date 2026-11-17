---
name: split-lockfile-upgrade-bins
description: Use when one lockfile must hold both patch and minor (or otherwise separate) dependency upgrades but each bin needs its own concern-atomic commit that stays self-consistent and green. Also covers ingesting a kwat Gemma-4 bf4 model package.
---

# Split dependency upgrade bins in one lockfile

`deps-upgrade` requires one concern per commit and a green state at every bin boundary, but a single resolver run produces one lockfile containing every tier. Run the bins as separate verified lock states.

## Procedure

1. Record the pre-campaign HEAD and snapshot the current `uv.lock` to a temp directory. This is the rollback anchor and the audit baseline.
2. Classify every candidate as patch, minor, or major. Majors are one commit each and need their own approval; they are not part of this split.
3. Resolve the **final** desired state first (all approved tiers together), run the full native gate, and save both the final manifest and the final lockfile to memory/temp. This proves the end state before you start carving bins.
4. For the first bin (patches): restore the pre-campaign manifest and lock into the repo, then run a targeted `uv lock --upgrade-package <pkg>==<ver>` for only that bin's packages. Never use a blanket `uv lock --upgrade` against open `>=` floors; it can pull majors. Inspect the lock delta and assert the changed set equals exactly the bin's packages and their required companions.
5. Run `uv sync --locked` plus the native suite on that bin's state. Commit only the lockfile (and any manifest lines belonging to that bin) with a message naming the versions.
6. For the next bin, **overwrite the repo manifest and lock with the saved final state** (not by re-resolving), then run the suite again. Commit the manifest plus lock for that bin. Each commit therefore lands a real, tested, resolvable state.
7. Confirm the working tree ends on the saved final state and `uv lock --check` passes. Diff the final lock against the pre-campaign snapshot and record the complete changed-package list in the report.

## Traps

- A temp-dir resolve uses the wrong interpreter. Anchor the resolve on the project's own `uv`/venv (Python 3.13 here), not the ambient conda Python, or pandas and marker-dependent versions drift. If a bin was resolved under the wrong interpreter, its lock is invalid; rebuild it under the project venv before committing.
- Never commit a bin's lock that silently drops another approved tier (for example the CVE-fix train). The final state must contain every approved bin's changes.
- Restoring the saved final state by re-resolving can move unrelated packages. Overwrite the exact saved bytes instead.
- Keep the lock diff and the manifest diff in the same commit when a manifest pin changes; a floating range without its lock commit makes the build non-reproducible.

## Proof

Each bin gets its own native run output recorded before its commit. The final run on the final state is the completion evidence. A failed bin is reverted to the previous bin's green state and reported with the offending package; never leave a bin failing or uncommitted.

## Absorbed situations

- gemma-bf4-package-ingestion (references/gemma-bf4-package-ingestion.md): Use when a kwat Gemma-4 bf4 package shows target.layers 0, bench fails with q_proj.weight or model.safetensors, or open_package rejects undeclared tensor_cache files. Fixes publisher, state dict bypass, and verification allowlist, then republishes. Not for wheel A/B runs: use skill://rebuild-reverted-optimization/references/tt-metal-wheel-kernel-ab.md

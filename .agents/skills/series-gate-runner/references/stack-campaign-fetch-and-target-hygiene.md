---
name: stack-campaign-fetch-and-target-hygiene
description: "Use during multi-worktree stacked-PR campaigns when running git fetch --prune, restoring local safety tags, or when parallel cargo builds hit disk quota or inode exhaustion."
---

# Stack campaign fetch and build-target hygiene

Two failure modes that recur in multi-worktree stacked-PR campaigns. Both destroy or block work silently.

## `git fetch --prune` deletes local safety tags

`git fetch --prune` pruned every local `local-wave2-*` tag that pointed at a commit the remote no longer advertised. The output lists them as `- [deleted] (none) -> local-wave2-03`.

The tags existed to keep abandoned local commits reachable after a `reset --hard` onto the bot's version. Losing them is losing the rollback.

Procedure:

1. Record every tag and its commit before fetching.
2. Fetch.
3. Re-create each tag from the recorded commit while the object still exists.

```bash
declare -A tags=( [local-wave2-03]=9257f2ae0 [local-wave2-04]=5af827bfd )
for tag in "${!tags[@]}"; do
  sha=${tags[$tag]}
  if git cat-file -e "$sha^{commit}" 2>/dev/null; then
    git tag -f "$tag" "$sha" >/dev/null && echo "$tag restored"
  else
    echo "$tag $sha missing"
  fi
done
```

Prefer `git tag -f` from recorded SHAs over re-deriving them. A shallow or already-pruned object cannot be recovered from the remote.

Resolve abbreviated SHAs to full ones when the campaign runs long, because a later `git gc` can repack and the abbreviation still works while the object survives; the check above distinguishes the two cases.

## Parallel cargo targets exhaust `/tmp`

Sharing one `CARGO_TARGET_DIR` across 11 worktrees, then leaving it under the repo, produced `Disk quota exceeded (os error 122)` and 95% inode use on `/tmp` (996k of 1.05M inodes).

Symptoms that are not compile errors:

- `failed to write .../invoked.timestamp`
- `failed to build archive ... Disk quota exceeded`
- sporadic "could not compile" on unrelated crates

Procedure:

1. Check both space and inodes: `df -h /tmp` and `df -i /tmp`.
2. Treat the target directory as regenerable and remove it whole.
3. Rebuild into a fresh path outside the repo.

```bash
rm -rf "$TARGET" && df -i /tmp && df -h /tmp
```

Do not delete the repository, worktrees, evidence directories, or local artifacts. Only caches.

Keep `du -sh` off huge trees: it walks millions of inodes and times out. Prefer `df` and directory counts.

## Distinguish real failures from environment failures

A test that fails only under parallel load is not a code failure. Rerun isolated before changing source:

- `process_epoch_is_strictly_monotonic_across_restart` failed on a node lock only in the full parallel run, then passed both isolated and fully serial.
- Report the isolated and serial evidence, not the parallel red.

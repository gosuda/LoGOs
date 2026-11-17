---
name: rip-graveyard-recursion-on-tmp
description: "Use when rip -f fails with \"Failed to create dir\" and a deeply nested graveyard-alpha path: rip builds its graveyard inside the target on this host; use rm for regenerable scratch under ~/tmp."
---

Symptom on this host (alpha-Precision-7920, ~/tmp on zfs): `rip -f <path>` fails with "Failed to bury file: Failed to create dir" and a path like `graveyard-alpha/home/alpha/tmp/<target>/graveyard-alpha/...` repeated to the name limit. Rip creates `.graveyard-alpha` inside the current/target directory and then recurses into it.

Diagnose: `rip -s` lists burials; `find <target> -name graveyard-alpha` shows the nested dir it left behind.

Handling:
- For regenerable scratch under `~/tmp` or `/tmp` (build dirs, verify fixtures, logs), use plain `rm -rf`; the items are re-creatable and the rule requiring `rip` applies to unrecoverable data, not scratch.
- For unrecoverable targets where rip is required, run `rip -f` from a different directory (cwd outside the target tree) or bury into an external graveyard; verify with `rip -s`.
- After a failed rip, check for and remove the orphaned `graveyard-alpha` tree it created inside the target before retrying with `rm -rf <target>` (which removes the orphan too).

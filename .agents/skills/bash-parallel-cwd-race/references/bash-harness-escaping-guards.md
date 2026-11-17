---
name: bash-harness-escaping-guards
description: "Use grep -F, --no-ext-diff, and real exit codes when driving bash through this harness: difft masks hunks, grep -c kills && chains, pipes mask exits, __zsh_like_cd breaks cd."
---

# Bash harness escaping guards

- `git diff` may be masked by a configured `diff.external` (difft): hunks render as `..` with no `+`/`-`. Use `git diff --no-ext-diff` for real hunks, `git show <sha>:<file>` for blobs, `--numstat` for change proof.
- `grep -cE 'pattern'` exits 1 on zero matches → `cmd && next` chains die silently on success. Run commands separately or append `|| true`.
- `cmd | tail` / `| head` reports the pipe's status, not the tool's. Capture `echo "EXIT:$?"` immediately after the tool, or `set -o pipefail`.
- `cd a && ... && cd b` may hit `__zsh_like_cd` function failures (command not found: __zsh_like_cd). Use `git -C <dir>` and per-command `cd` in separate bash calls for cross-repo work.
- `git push --force-with-lease=<ref>:<sha>` needs a real object name; a wrong-length/guessed sha fails `cannot parse expected object name`. Fetch the remote ref first, then lease by name only (`--force-with-lease=<ref>`) or against the fetched SHA.
- `git push <refspec>` without the remote name can rewrite the refspec into a hostname (`Could not resolve hostname head`). Always `git push <remote> <src>:<dst>` explicitly.

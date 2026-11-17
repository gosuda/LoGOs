---
name: forgejo-flip-push-target
description: "Push the local Forgejo backend-flip branch in git-renewed without violating Forgejo's AI ban"
---

When asked to publish `git-renewed/forgejo` work:

1. Forgejo's CONTRIBUTING.md bans AI-authored contributions. NEVER push to `codeberg.org/forgejo/forgejo` without explicit user override.
2. The work lives in `git-renewed/forgejo/` — a nested git checkout (gitignored by parent), branch `forgejo`, ~17 commits on top of `origin/forgejo` (tip `e20fb7692f` at last push).
3. Approved push target: `gitlab.com/metaphorics/forgejo-ruk-backend` (private). Remote name `gitlab`, URL `https://gitlab.com/metaphorics/forgejo-ruk-backend.git`. SSH `git@gitlab.com` fails (no key) — always HTTPS + credential helper.
4. Repo already exists; only `git push gitlab forgejo:forgejo` is needed on subsequent pushes.
5. Verify with `glab api projects/metaphorics%2Fforgejo-ruk-backend/repository/branches/forgejo` — compare `commit.id` to `git rev-parse HEAD`.
6. `forgejo/` is a separate git dir inside `git-renewed`; always `git -C forgejo` or `cd forgejo`, never edit it from the parent repo's git ops.

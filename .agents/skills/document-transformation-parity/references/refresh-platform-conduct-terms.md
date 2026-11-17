---
name: refresh-platform-conduct-terms
description: "Use when re-verifying or extending the platform_conduct block in ~/.omp/agent/AGENTS.md against GitHub, GitLab, or another host's terms, AUP, API terms, or rate-limit docs."
---

# Refresh the platform_conduct block

The block in `~/.omp/agent/AGENTS.md` (`<platform_conduct>`) carries a `verified <date>` stamp. Re-ground it from primary sources when the stamp is old, a host is added, or a policy change is suspected. Edit only the file the user names; do not touch other doctrine carriers unless asked.

## Sources (read the page, not a search snippet)

| Host | Page | Take from it |
|---|---|---|
| GitHub | https://docs.github.com/en/site-policy/github-terms/github-terms-of-service | §B.3 bot accounts and machine accounts, §C acceptable use, §H API terms (no shared tokens, no spam use of API data) |
| GitHub | https://docs.github.com/en/site-policy/acceptable-use-policies/github-acceptable-use-policies | §4 spam, inauthentic activity, rank abuse; §10 advertising |
| GitHub | https://docs.github.com/en/rest/using-the-rest-api/best-practices-for-using-the-rest-api | serial requests, 1 s between mutations, retry-after, x-ratelimit-reset, x-poll-interval, etags |
| GitLab | https://about.gitlab.com/terms/ | index: Subscription Agreement covers Free tier, AUP, API Terms |
| GitLab | https://handbook.gitlab.com/handbook/legal/acceptable-use-policy/ | spam, unsolicited contact, impersonation, overburdening |
| GitLab | https://handbook.gitlab.com/handbook/legal/api-terms/ | §1.3 no shared tokens, no masked identity, limits, no scraping, no benchmarking |
| GitLab | https://docs.gitlab.com/user/gitlab_com/rate_limits/ | 429, Retry-After, 15-minute IP ban after 300 failed auths per minute, note and issue creation limits |
| GitLab | https://docs.gitlab.com/administration/settings/user_and_ip_rate_limits/ | RateLimit-* header names (self-managed operators set their own limits) |

## Traps

- `docs.gitlab.com/security/rate_limits/` is a stub that redirects; use `/rate_limits/` (self-managed) or `/user/gitlab_com/rate_limits/` (GitLab.com).
- GitLab application-level limits (note creation, issue creation) send no RateLimit-* headers. A 429 can arrive while headers show quota left. Keep that sentence in the block.
- GitLab's AUP AI section governs GitLab's own AI services only; do not cite it for agent behavior.
- The injected memory line "Strictly comply with ... Terms of Service" lives under `~/.omp/agent/memories/sharpshooter/<project>/product.md`, not in AGENTS.md. Update it alongside the block so the two agree.
- Do not cite `local://` paths inside AGENTS.md; they are session-scoped and go dead.

## Procedure

1. Read each source above; note changed clauses.
2. Edit the five lines (Scope, Terms, Consent, Substance, Volume, Limits, Stop) with `edit`; keep the stamp date from `date -u +%F`.
3. Check no two lines conflict (Limits retry rules versus Stop halt rule must agree: halt writes on 429, resume reads after Retry-After, 60 s if absent, jittered backoff, retry cap).
4. Commit `AGENTS.md` alone with `git -C ~/.omp/agent commit --only -F - -- AGENTS.md`. The repo carries unrelated staged churn (config.yml, managed-skills, exported_memory.txt); `--only` keeps it out. Do not push to `main` without a plain-language request (see `omp-agent-git-publishing`).

## Settled user decisions (2026-10-16)

- Enforcement is prose in AGENTS.md only; no reminder rule.
- Unknown hosts reuse the GitHub and GitLab discipline; a stricter visible operator term wins.
- On a 429 or rate-limit 403, halt writes on that host; reads resume after Retry-After.

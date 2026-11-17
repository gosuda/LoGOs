---
name: bypass-github-push-protection-with-unblock-token
description: "Land a branch whose git push is blocked by GitHub secret-scanning push protection when the flagged values are non-confidential (public OAuth client ids/secrets, test fixtures), using the documented bypass API with the push's own unblock token"
---

# Bypass GitHub push protection with the push's unblock token

Use when `git push` fails with `GH013` / `GITHUB PUSH PROTECTION` and the flagged values are
genuinely not confidential: public installed-application OAuth clients, or synthetic test
material. Never use it for a live credential; rotate those instead.

## First, reduce the detections

Split the two cases before touching the host:

- **Test fixtures** that transcribe a production value: replace the literal with a digest pin
  (SHA-256 hex) and keep the shape assertions. The transcription guard survives; the bytes do
  not go public. This alone cut a real case from eight detections to four.
- **Production values** documented as public by the vendor: keep them and bypass. Establish the
  basis from the vendor's own documentation, not from a code comment. For Google desktop
  clients: "Desktop apps are public clients" (OAuth 2.0 for Desktop Apps) and "the client secret
  is obviously not treated as a secret" (installed-app guide).

## The sequence

1. Push and capture stderr. Each detection prints its own unblock URL:

   ```bash
   git push upstream <branch> > /tmp/push.out 2> /tmp/push.err; echo "PUSH=$?"
   grep -oE 'https://github.com/<owner>/<repo>/security/secret-scanning/unblock-secret/[A-Za-z0-9]+' \
     /tmp/push.err | sort -u
   ```

2. One bypass call per detection. The token from the URL is the `placeholder_id`; `reason` is
   `false_positive` (or `used_in_tests`, `will_fix_later`). Space the calls.

   ```bash
   gh api -X POST repos/<owner>/<repo>/secret-scanning/push-protection-bypasses \
     -f reason='false_positive' -f placeholder_id='<TOKEN_FROM_URL>'
   ```

   200 returns `{"reason":...,"expire_at":...,"token_type":"GOOGLE_OAUTH_CLIENT_SECRET"}`. The
   `token_type` tells you which detection you just cleared.

3. Re-push within the token lifetime (about three hours). The branch then creates normally.

## Traps

- The REST docs describe `placeholder_id` as coming from a push-protected REST route. A blocked
  **`git push`** also works: its unblock token is accepted verbatim. Verified end to end.
- The count matters: eight detections need eight calls. Clear them all before re-pushing, or the
  push fails again with the remainder.
- Treat this as an outward write. Show the enumerated detections and the reason, and get the
  user's approval of that exact set before the first call.
- Never print secret values, prefixes, or lengths that identify a credential. Report
  `file:line` and detection count only.
- A bypass is a maintainer assertion, not a way around a live secret. If the value authenticates
  to a real account, rotate it and rewrite history instead.

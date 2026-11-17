---
name: fetch-llms-txt-hostile-endpoints
description: "Search, fetch, and artifact resolution from hostile endpoints: handles curl 202 JS challenges, 0.0.0.0 or :: DNS null-routes, and text/html app shells for .txt URLs. Probes failure modes and fetches with validation guards."
---

# Fetch llms.txt from hostile endpoints

Vendor doc sites serve `llms.txt` and `llms-full.txt`, but three failure modes silently corrupt a mirror. Probe first, then guard.

## Procedure

1. Probe before designing the fetch.
   ```bash
   curl -sSL -o /dev/null -w '%{http_code} %{size_download} %{content_type}\n' -A Mozilla/5.0 <url>
   ```
2. Read the probe result as one of three failure modes.
   - `202` plus 0 bytes is a JS-challenge WAF. AWS WAF does this, for example developers.binance.com.
   - `curl: (7)` instantly plus `getent hosts <host>` returning `0.0.0.0` or `::` is a local DNS null-route.
   - `200` plus `text/html` for a `.txt` URL is an HTML app shell. The file does not exist. ReadMe.io-hosted docs serve only `llms.txt`, and their `llms-full.txt` is an app page or 404.
3. Solve a WAF challenge with headless Chrome, which executes it within a virtual-time budget. No puppeteer needed.
   ```bash
   google-chrome --headless=new --disable-gpu --no-sandbox \
     --user-data-dir=<persistent-profile-dir> --virtual-time-budget=60000 \
     --dump-dom <url>
   ```
4. Recover verbatim text from the wrapped DOM.
   ```python
   m = re.search(r"<pre[^>]*>(.*)</pre></body></html>\s*$", dom, re.S)
   text = html.unescape(m.group(1))
   ```
   This is byte-faithful because the source is plain text: every `<` was escaped, so no literal `</pre>` can occur inside. When comparing lengths against an in-page JS `fetch().text()`, remember JS counts UTF-16 code units and astral chars count twice.
5. Keep the profile dir persistent so the WAF token cookie survives, and retries and later runs clear instantly. Reject the result if it still contains `awsWafCookieDomainList` or `challenge-container`, and retry once because the first pass often only mints the token.
6. Defeat a DNS null-route by resolving out-of-band through DoH and pinning the address. `1.1.1.1` is an IP and immune to the block.
   ```bash
   curl -sS 'https://1.1.1.1/dns-query?name=<host>&type=A' -H 'accept: application/dns-json'
   # take the first A record in Answer (chase CNAME entries inside the same array)
   curl -fsSL --resolve <host>:443:<ip> <url>
   ```
   Resolve at runtime and never hardcode the IP, because CDN rotation changes it.
7. Fetch and validate every guard below on every run.
   - Use `curl -f` so 4xx/5xx fail loudly. Check exit codes 6/7 to trigger the DoH fallback.
   - Reject bodies starting with `<!DOCTYPE` or `<html`. An HTML body for a `.txt` target is always junk.
   - Enforce a per-target min-byte floor of about half the observed size, so a truncated or challenge body never lands.
   - sha256-compare against the existing mirror and write atomically (tmp plus `os.replace`) only on change.
8. Write all-or-nothing per source: fetch and validate all of a source's targets before writing any.

## Verify

The mirror files byte-compare equal to the served text, contain no `awsWafCookieDomainList` marker or HTML prefix, and no target was written before all validated.

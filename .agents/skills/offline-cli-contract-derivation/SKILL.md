---
name: offline-cli-contract-derivation
description: "Derive a verified, offline-safe integration contract (flags, wire format, exit codes) from an installed third-party CLI without contacting paid or licensed endpoints"
---

# Offline CLI contract derivation

Use when integrating with an installed third-party CLI whose wire behavior is undocumented or misdocumented, and paid/licensed paths must not be exercised. Produces a verified contract (flags, output format, exit codes, failure shapes) plus a safe-flag set, all from offline evidence.

## Procedure

1. **Triage the launcher, not just the binary.** `file`, `strings -n 8`, `readelf -h` on the real executable the launcher execs (often a sibling binary, not the script on `$PATH`). Record version strings exactly; they anchor every later claim.
2. **Find the offline seam before anything else.** Look for echo/dry-run/`--provider echo`-style modes. Prove the seam is network-free: `strace -f -e trace=network -o trace.log <cmd>` and assert zero `AF_INET`/`AF_INET6` sockets. Local `AF_UNIX` (nscd) and `AF_NETLINK` (route table) probes are fine; nothing leaving the host is not.
3. **Capture the real wire format.** Run through the seam with JSON output redirected to a file. Count records, enumerate every field, and diff against what the vendor's schema/type exports claim — packaged CLIs routinely emit a different shape than their stable schema documents (observed: raw envelope records where docs promised framed `{method, params}`).
4. **Separate observed from inferred.** Mark every failure shape the seam cannot produce as `[INFERENCE]` with the field-design basis. An echo provider with no failure mode proves nothing about error payloads; say so in tests and docs.
5. **Probe exit codes and pre-run rejections** (bad flags, missing prompt, bad workspace) through the seam only. These surface as stderr + exit status, never as protocol frames; a host must branch on exit code + sanitized stderr, not a protocol error registry.
6. **Extract the flag invariants:**
   - Always-required safety flags (e.g. auto-update killers, non-interactive env).
   - Environment traps (e.g. TMPDIR inside the workspace failing startup — put temp roots outside it).
   - A banned list: every flag that widens sandbox/approvals/trust must be structurally impossible for the integration to pass, enforced by an argv negative-contract test.
   - Test-only seams (echo provider) passed via an internal option, never a user-facing argument.
7. **Prove with tests that survive CI:** parser transformation tests against captured real output (input data, computed assertions), the argv negative contract, sanitization tests, and one end-to-end smoke **gated on binary presence** (CI machines lack the binary — skip with a reason). Long prompts go through files (`--prompt-file`), never argv.
8. **Write the contract to a durable location** (repo docs, not `/tmp`); /tmp reports vanish on reboot and re-derivation costs an hour.

## Failure modes seen

- Docs/schema disagreeing with actual output shape — always trust the capture.
- Successful runs containing per-task failure records; only the terminal/summary record decides run status. Verify which record is authoritative before mapping errors.
- Streamed records not matching per-stream sequence numbers; parse in arrival order.

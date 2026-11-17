---
name: omp-provider-plugin-compiled-marketplace-proof
description: 'Use when verifying an omp provider or OAuth plugin end to end through a released compiled binary and a clean `HOME` profile via the `plugin@marketplace` install path before publishing. Not for `dist` or native-addon shadowing checks: use verify-omp-plugin-package-artifacts.'
---

# Compiled-binary marketplace proof

A standalone omp extension that registers a model provider or OAuth login needs this proof before publishing.

## Procedure

1. Download the released compiled binary matching the plugin's minimum supported omp version and verify its version explicitly.
2. Create a fresh temporary `HOME` and do not reuse the developer's normal profile.
3. Using the compiled binary and the clean `HOME`, add the candidate marketplace and install `plugin@marketplace`. Use a local repository while testing and the public repository after publishing. Confirm the installed version matches the candidate metadata.
4. Do not substitute direct source imports or `loadExtensions()` alone, since those miss compiled-binary module-resolution failures.
5. Launch the compiled binary with the same clean `HOME` and run `/login`. Select the provider and let the user complete browser authorization when account interaction is required.
6. Verify the clean profile contains a usable credential by checking only a boolean and never printing the token. Reaching the authorization URL and polling is not completion, and a timeout leaves this gate failed.
7. With the credential stored in that clean profile, run non-interactive compiled-binary turns through one base model. Add one local alias that must serialize a different wire model id or context option. Add any provider-specific mode that changes request shaping when applicable.
8. Assert semantic output, not merely non-empty stdout, and bound every subprocess with a deadline.
9. Treat a cached-token run as useful for isolating plugin loading and transport behavior, but it does not replace the fresh-login gate.
10. On a newer host that bundles the provider natively, install and load the plugin. Assert the extension load has no errors and zero duplicate provider registrations occur.
11. Publish only after all gates pass: keep the candidate branch and version unpublished while fresh login remains unverified. After publication, repeat the clean-home marketplace add and install from the public repository and rerun the compiled inference smoke.

## Verify

The compiled binary under a clean `HOME` completes marketplace install, fresh `/login`, and semantic inference on every required model path, before and after publication.

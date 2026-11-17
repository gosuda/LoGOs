---
name: vitest-jsdom-node-webstorage-isolation
description: 'Use when Vitest with jsdom fails because localStorage is undefined on a newer Node runtime. Covers distinguishing Node Web Storage globals from jsdom storage before changing tests or application code.'
---

# Restore jsdom storage without changing application code

## Trigger

Vitest uses `environment: "jsdom"`, but tests fail at `localStorage.clear()` because `localStorage` is undefined. This was observed with Node v26.10.0 and Vitest v4.0.18. Treat those versions as incident evidence, not required pins or a claim about all versions.

## Procedure

1. Read the test environment configuration and setup file. Confirm that jsdom should supply browser storage and that setup code does not intentionally remove or replace it.
2. Record the actual Node version. Inspect `node --help` for `--no-experimental-webstorage`; do not assume every runtime supports it.
3. Run the same failing test command from the package directory with `NODE_OPTIONS=--no-experimental-webstorage`. Preserve any unrelated existing Node options when composing the environment.
4. Read the exit code and test results. If the storage failures disappear, classify this as a host/test-environment collision. Report the exact process-only override required for verification.
5. If the failure remains, investigate its actual cause. Do not keep repeating the override as a generic repair.

## Boundaries

- Do not rewrite application storage code, weaken assertions, or install a fake localStorage merely to satisfy this host.
- Do not configure Node's file-backed localStorage as a replacement for jsdom's browser-origin storage.
- A missing Vitest executable is a separate dependency-installation problem. Restore dependencies from the package's existing lockfile before diagnosing runtime globals.
- Do not claim plain `npm test` passed when only the environment-qualified command passed.
- If CI uses a different declared Node runtime, distinguish the local workaround from evidence about that runtime.

## Verified incident

A repository's plain frontend test command failed in its API-client and page tests at `localStorage.clear()`. After restoring locked dependencies, running the unchanged suite from the frontend directory with the Node Web Storage override passed all tests. No frontend source or test-configuration edit was needed.

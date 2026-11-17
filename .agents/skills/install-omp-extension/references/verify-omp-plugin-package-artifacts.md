---
name: verify-omp-plugin-package-artifacts
description: 'Use when an omp plugin publishes a generated `dist` entrypoint or a staged native addon that stale or development artifacts can shadow. Not for compiled-binary marketplace proof. Use omp-provider-plugin-compiled-marketplace-proof.'
---

# Verify plugin package artifacts

A published `dist` entrypoint or staged native addon can be shadowed by stale or development artifacts, so source-level tests alone do not prove the package.

## Procedure

1. Make the clean-check ordering explicit. When `dist` is ignored and tests import the published entrypoint, the verification command must build TypeScript before test type-checking or test execution:

   ```text
   build:ts -> lint -> source type-check -> test type-check -> tests -> native checks
   ```

2. Do not rely on a stale local `dist`. Prove the ordering once by removing the generated directory with the repository-approved trash command and running the complete check, which must recreate `dist` and pass.
3. Keep publish ordering self-contained: a publish hook must build every generated artifact before any package-entrypoint smoke test that consumes it.
4. Import the path named by `package.json` `main` or `omp.extensions` in at least one acceptance test, not only `src/index.ts`. Exercise a security- or behavior-sensitive path through that built entrypoint to catch source and build drift.
5. For terminal text fallback, include CR, ANSI or CSI or OSC controls, and a backtick run. Assert that CR and CRLF normalize to LF, terminal controls do not survive, and the wrapper fence is longer than every source backtick run.
6. Isolate the staged native binary, because a development loader often searches both the packaged platform directory and Cargo target directories. A valid `target/release` artifact can hide a missing or corrupt staged file, so calling the repository loader does not prove the packaged binary works. Create a temporary package tree containing only:

   ```text
   <temp>/index.js
   <temp>/<platform>-<arch>/<native-library>
   ```

7. Dynamically import `<temp>/index.js` with a unique query string, since the module path is genuinely runtime-selected. Validate the imported namespace before calling it, and assert it reports available and produces a PNG signature. The temporary tree has no `target/release` or `target/debug`, so the test cannot pass through development fallbacks.
8. Run a second temporary-tree case with only `index.js`. Assert that import succeeds, availability is false, and rasterization reports the missing-artifact paths.
9. Distinguish tool images from transcript messages. On OMP 17.2.12, extension custom transcript renderers do not receive the host image budget. For an additive assistant-fence detector, render bounded ASCII in the appended custom message. Return PNG image blocks through an explicit tool result, where the host owns image handling. Name settings so they do not promise PNG for the automatic transcript path, for example `toolRenderMode` rather than a global `renderMode`.

## Verify

Retain five separate proofs before reporting completion:

- A complete check from a missing `dist` directory.
- A package-entrypoint behavior test through generated `dist`.
- An isolated staged-native PNG test.
- A missing-native safe-load test.
- A real OMP PTY smoke showing the registered tool in `/tools`.

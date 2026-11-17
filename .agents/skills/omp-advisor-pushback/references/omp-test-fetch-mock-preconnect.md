---
name: omp-test-fetch-mock-preconnect
description: 'Use when writing or fixing fetch mocks in oh-my-pi tests: Bun''s `typeof fetch` includes `preconnect`, so a plain async function fails `bun check` with `TS2741` unless cast as `unknown as typeof fetch`. Not for mocking non-fetch HTTP clients.'
---

# oh-my-pi test fetch mocks

Test fixes in oh-my-pi (`can1357/oh-my-pi`, fork `metaphorics/oh-my-pi`) that stub `fetch` must satisfy Bun's `typeof fetch`, which includes `preconnect`. A plain async function fails `bun check` with `TS2741: Property 'preconnect' is missing`.

## Procedure

1. Use the house cast pattern from `packages/coding-agent/test/tools/image-gen.test.ts`:
```ts
fetchSpy = spyOn(globalThis, "fetch").mockImplementation(
  (async (input: string | URL | Request) => { ... }) as unknown as typeof fetch,
);
```
2. Wrap the arrow in parens before casting. A block-bodied arrow cannot take `as` directly: `mockImplementation(async () => { ... } as unknown as typeof fetch)` fails parse with `expected , but instead found as`, so the form is `(async () => { ... }) as unknown as typeof fetch`.
3. Keep the double cast. `as typeof fetch` alone is not enough for `spyOn(...).mockImplementation(...)`: the argument must satisfy the full `typeof fetch` object type, so `as unknown as typeof fetch` is the form that passes.
4. Re-run `bun check` after any template-literal or cast edit, because string edits break only at type-check time.

## Companion rules in that tree

- A `let spy: T | undefined` assigned inside a helper (`setupNpmFetch`) is invisible to TS flow analysis. At the use site write `spy?.mockRestore()` rather than `spy!` (biome frowns on non-null assertions).
- Mock factories: drop unused parameters instead of keeping them. Biome `noUnusedFunctionParameters` flags them, and a param passed but never read (e.g. a `redirectMap` the factory ignores) is dead weight. Remove it from the opts type, the factory, and the call site together.
- Biome `useTemplate` wants `` `^${"1.0.0".repeat(60)}` `` over `"^" + "1.0.0".repeat(60)`.

## Traps

- Host natives build failure that looks like the PR: `bun --cwd=packages/natives run build` fails on this Linux host inside `libaudiopus_sys`, even on pristine upstream/main. The error is `R_X86_64_PC32` against `stderr`, non-PIC `celt.o`, and it is host-inherited. Prove isolation with `git diff --stat` (a TS-only diff cannot affect the Rust link) and disclose it in the PR body.

## Verify

`bun check` (TypeScript and Rust) passes, then focused `bun test <files>` passes. That gate order works on this host.

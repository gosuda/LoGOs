---
name: omp-plugin-import-sidecar
description: 'Use when making an oh-my-pi plugin start fast by emitting a hash-bound `.omp-imports.json` sidecar next to the prebuilt ESM entry so the host skips its Babel graph scan.'
---

# Import sidecar for fast plugin startup

The omp extension loader runs a full `@babel/parser` and `@babel/traverse` pass over every plugin's bundled ESM entry. It runs once in graph collection and again in the load-time rewrite hook. For multi-MB bundles this costs seconds per plugin per launch. A hash-bound import sidecar lets the host skip the scan for self-contained bundles.

## Procedure

1. Emit `<entry>.omp-imports.json` next to the built entry, for example `dist/index.js.omp-imports.json`, with this shape:

   ```json
   {
     "version": 1,
     "sha256": "<hex SHA-256 of the exact built entry source>",
     "imports": [
       { "kind": "import-statement", "specifier": "@oh-my-pi/pi-ai", "start": 120, "end": 140 },
       { "kind": "dynamic-import", "specifier": "fs", "start": 300, "end": 304 }
     ]
   }
   ```

2. Set `start` and `end` to the byte offsets of the JSON-quoted specifier token, quotes included, so `source.slice(start, end) === JSON.stringify(specifier)`.
3. Keep entries in `scanImports` order, non-overlapping and ascending.
4. Allow only the `import-statement` and `dynamic-import` kinds, with dynamic imports valid only for node builtins.
5. Generate the sidecar in the build script with `Bun.Transpiler.scanImports`:

   ```ts
   import * as module from "node:module";

   const result = await Bun.build({ entrypoints: ["src/index.ts"], outdir: "dist", naming: "index.js", target: "bun", format: "esm", external: ["@oh-my-pi/*"] });
   if (!result.success) throw new Error(result.logs.map(String).join("\n"));

   const source = await Bun.file(outfile).text();
   const scanned = new Bun.Transpiler({ loader: "js" }).scanImports(source);
   let cursor = 0;
   const imports = scanned.map((found) => {
     if (found.kind !== "import-statement" && (found.kind !== "dynamic-import" || !module.isBuiltin(found.path))) {
       throw new Error(`Unsupported ${found.kind} import: ${found.path}`);
     }
     const token = JSON.stringify(found.path);
     const markers = found.kind === "dynamic-import" ? [`import(${token})`] : [`from ${token}`, `import ${token}`];
     const match = markers
       .map((marker) => ({ marker, offset: source.indexOf(marker, cursor) }))
       .filter((m) => m.offset >= 0)
       .sort((a, b) => a.offset - b.offset)[0];
     if (!match) throw new Error(`Cannot locate ${found.kind} token: ${found.path}`);
     const start = match.offset + match.marker.indexOf(token); // NOT marker.length - token.length
     const end = start + token.length;
     cursor = end;
     return { kind: found.kind, specifier: found.path, start, end };
   });
   const sha256 = new Bun.CryptoHasher("sha256").update(source).digest("hex");
   await Bun.write(`${outfile}.omp-imports.json`, JSON.stringify({ version: 1, sha256, imports }, null, 2) + "\n");
   ```

6. Compute `start` as `match.offset + match.marker.indexOf(token)`, never `marker.length - token.length`. The latter is wrong for `import("fs")`, where the token is not at the marker's end, and silently produces a misdirected range that the host rejects.

## Host behavior

- The host parses and validates the sidecar shape.
- The host recomputes the entry SHA-256 and rejects on mismatch.
- The host rescans with `Bun.Transpiler.scanImports` and requires a one-for-one match on order, kind, specifier, and each range slicing to the exact quoted token.
- The host rewrites only declared host imports by range, then rescans the rewritten source and falls back when any unsupported bare import remains.
- Any failure, including a missing sidecar, stale hash, range or specifier mismatch, or non-host bare import, falls back to the Babel graph path. No sidecar means the old path, fully backward compatible.

## Rules

- Keep `@oh-my-pi/*` packages external in the bundle. Bundling them duplicates host singleton identity such as `ToolAbortError` and breaks runtime behavior.
- Ship `dist`, entry plus sidecar, in the package `files` allowlist.
- Add `scripts/**/*.ts` to tsconfig `include` so the build script is typechecked.
- Test the package boundary: load the manifest-declared built entry and assert registered tools and host reference identity.

## Verify

A plugin with a valid sidecar loads without the Babel pass. Corrupting or removing the sidecar falls back to the old path with no error.

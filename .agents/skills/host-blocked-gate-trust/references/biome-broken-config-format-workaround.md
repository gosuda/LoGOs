---
name: biome-broken-config-format-workaround
description: 'Use when bun check, bun fmt, or biome abort with a biome.json config deserialization error such as an unknown key. Format changed files through a temporary config without editing the broken one.'
---

# Format around a broken biome.json

Biome validates the entire `biome.json` before doing anything. One invalid key, for example `rules.preset`, an unknown linter group, or a typo, makes biome exit during config deserialization. `biome check`, `biome format`, `biome lint`, and wrappers such as `bun check` and `bun fmt` all fail before touching a file. The error looks like:

```
biome.json:12:4 deserialize
  × Found an unknown key `preset`.
configuration
  × Biome exited because the configuration resulted in errors.
```

## Procedure

1. Leave the broken `biome.json` alone. It is almost always an in-flight user edit or a binary and config version mismatch, so editing it can clobber user work.
2. Report it as a pre-existing, unrelated blocker. Never claim `bun check` or `bun fmt` passed when they were blocked. State that they were attempted and blocked by the config error.
3. Read the repo's `biome.json` and copy its `formatter` and `javascript` blocks verbatim into a minimal temp config. The `formatter` config does not depend on the broken `linter.rules`.

   ```jsonc
   // /tmp/biomefmt/biome.json
   {
     "formatter": { "enabled": true, "indentStyle": "tab", "indentWidth": 3, "lineWidth": 120, "lineEnding": "lf" },
     "javascript": { "formatter": { "semicolons": "always", "quoteStyle": "double", "trailingCommas": "all", "bracketSpacing": true, "arrowParentheses": "asNeeded" } }
   }
   ```

   Use the actual values from the project's `biome.json`, not these. They must match so formatting is identical to CI.
4. Run the biome formatter against the explicit changed files, pointing `--config-path` at the temp directory.

   ```bash
   bunx biome format --write --config-path /tmp/biomefmt path/to/changed1.ts path/to/changed2.test.ts
   ```

   `--config-path` takes a directory containing `biome.json`. Dropping `linter`, `files`, and `assist` avoids the broken key and any `files.includes` filtering of explicitly passed paths.
5. Read `Formatted N files ... No fixes applied` as already conformant. Remove the temp dir afterward with `rm -rf /tmp/biomefmt`.
6. Type-check separately, because `bun test` strips types and will not catch type errors. Run the package's own checker directly, for example `bun run check:types` which calls `tsgo -p tsconfig.json --noEmit`. Errors in untouched files are pre-existing. Attribute them, do not fix them.
7. Verify behavior with `bun test <affected files>`. For a rigorous red-to-green, `git stash push -- <srcfile>` reverts only the implementation while keeping new tests, so the new tests fail. `git stash pop` then restores.

## Verify

Changed files are formatted with the project's own formatter values, and the broken `biome.json` is untouched. The report states that `bun check` and `bun fmt` were blocked rather than passed.

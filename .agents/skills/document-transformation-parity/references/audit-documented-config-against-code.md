---
name: audit-documented-config-against-code
description: 'Use when documenting or reviewing env vars, config keys, or CLI flags that claim an effect, or when a reviewer claims a setting is inert or accepted but not honored. Not for auditing general CLI reference docs: use ground-cli-docs-in-verified-behavior.'
---

# Audit documented config against code

A config table in docs is a promise, and the parse site proves only that a value is accepted, never that it is honored. Fields populated from the environment or a config file can stay unread forever while a `TRACKED_VARS`-style list turns them into published guarantees. The dangerous case is policy: an allow or deny list documented as a compliance control that nothing consults.

## Procedure

1. Enumerate the fields the config parses into, not the key names. Find the struct.
2. Grep each field for production reads, excluding tests and the definition file.

   ```bash
   grep -rn "\.<field>\b" src --include=*.<ext> | grep -v "/tests/" | grep -v "<definition-file>"
   ```

   Script the loop and print a count per field. Zero production hits means the field is dead.
3. Classify every field into three buckets. `honored` has a read site, so cite `file:line` as the evidence. `accepted but not honored` is parsed but never read. `partial` is read on some paths only. A common partial shape is a global that merges the value while one command reads the raw flag. Name the exact command that misses it.
4. Check for an external consumer before calling a field dead. HTTP clients auto-detect proxy variables and runtimes read locale or `TZ` directly, so verify the effect in the dependency's own source and cite it. Report those fields as working outside the config layer.
5. Route each bucket. Document the effect and its default for honored fields. Move not-honored fields to the limitations table. Document both the effect and the gap in one row for partial fields.

## Limitations table

- Publish a dedicated section instead of softening the wording, because `may not apply` still lets a reader infer support.

  ```markdown
  ## Accepted but not honored

  Parsed for compatibility. These currently have no effect.

  | Variable | Parsed as | Current consequence |
  |---|---|---|
  | `X` | `Env::x` | <what actually happens instead> |
  ```

- Remove those rows from every effect table, or replace the effect cell with a pointer here. A reader scanning one table must not conclude the setting works.
- State the real behavior in the consequence column, not the absence of the feature: `downloads use the catalog URL, so an internal mirror is ignored` beats `not implemented`.
- Say plainly that a dead set presented as enforcement or compliance is not a control.
- Delete a section that is entirely dead rather than leaving a table of inert settings.

## Safety flags

- Treat an inert safety affordance such as `--dry-run`, `--check`, `--no-write`, or a deny list as a code defect, not a doc caveat. Accepting the flag and mutating anyway is a defect. Implement it or refuse the combination before any mutation, matching the refusal pattern the codebase already uses.
- Prove the guard with a regression test. Neutralize the guard (`if false && cond`), confirm the test fails, restore it, and confirm the test passes. A guard test that passes with the guard removed defends nothing.

## Generated references

- When a command reference is generated from `--help`, keep it that way. Extend the generator instead of hand-editing, and recurse into nested subcommands.
- Attach runtime caveats such as a flag parsed but refused as notes directly beneath the block they qualify. A caveat in a distant section does not reach the reader who scanned the flag list.

## Verify

- Every documented setting has a cited production read site or appears in the limitations table.
- No effect table lists a dead setting.
- Every inert safety flag is fixed in code with a mutation-checked test, not documented as broken.

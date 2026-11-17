---
name: audit-dropped-args-at-branch
description: 'Use when a review finding or bug report says a CLI flag or option is accepted but ignored on a dispatch branch, adapter, or conversion into a narrower struct. Not for a config field that is parsed but never read anywhere: use audit-documented-config-against-code.'
---

# Audit dropped args at a branch

A finding of the form `flag accepted but does nothing when another flag is given` is almost never about the named flag. It is about a branch that converts a wide argument struct into a narrower one and drops whatever does not fit. Fixing the named flag alone installs a special case, and the next review round reopens it with the next flag.

## Procedure

1. Find the branch and both structs, the wide source and the narrow destination it converts into.

   ```bash
   # the wide source struct (CLI args)
   sed -n '/pub struct InstallArgs/,/^}/p' src/cli.rs
   # the narrow destination it converts into
   sed -n '/pub struct Args/,/^}/p' src/ops/cask/install.rs
   ```

   List every source field the destination cannot carry. That set, not the reported flag, is the defect.
2. Classify each dropped field and weight by blast radius. A dropped `--dry-run` or `--only-dependencies` is worst, because the flag asked the system not to mutate and dropping it mutates.

   | Class | Action |
   |---|---|
   | Meaningless on this path | Refuse, because silently ignoring is a lie |
   | Meaningful but unimplemented | Refuse, naming the flag |
   | Genuinely irrelevant, already covered by another field | Leave, and say why in a comment |
3. Replace the special case with one guard over a list. It beats N branches and fails safe for fields added later.

   ```rust
   /// Name the first flag the narrow path cannot carry.
   fn unsupported_flag(args: &WideArgs) -> Option<&'static str> {
       [
           (args.only_dependencies, "--only-dependencies"),
           (args.dry_run, "--dry-run"),
       ]
       .into_iter()
       .find_map(|(present, flag)| present.then_some(flag))
   }
   ```

   Order entries to match the source struct so the message is stable.
4. Test the whole list, not one entry. Loop the flag list in one test and assert the refusal names the flag. Then mutation-check every entry by neutralizing one at a time and confirming the test fails.

   ```bash
   F=src/dispatch.rs; cp "$F" /tmp/guard.bak
   for flag in only_dependencies dry_run build_from_source; do
     sed -i "s/(args\.$flag, \"--/(false \&\& args.$flag, \"--/" "$F"
     cargo test guard_test >/dev/null 2>&1 \
       && printf "  %-20s MISSED\n" "$flag" \
       || printf "  %-20s CAUGHT\n" "$flag"
     cp /tmp/guard.bak "$F"
   done
   cmp -s "$F" /tmp/guard.bak && echo restored
   ```

   Run the loop in a shell with a real timeout, never in a short-lived eval cell. An interrupt mid-loop leaves a mutant on disk.
5. Confirm on the built binary. Exercise each refusal through the actual binary, plus one control that must still succeed and one unaffected sibling path.
6. Let docs follow the code. When a reviewer offered `reject the combination or scope the documentation`, prefer rejecting, because scoping the text leaves the other dropped fields lying. State the narrow path's real accepted surface, meaning the flags it carries, not the larger set it parses.

## Verify

Every field the narrow path cannot carry is refused by name or commented as already covered. The mutation check reports CAUGHT for every entry, and the built binary refuses each flag while the control still succeeds.

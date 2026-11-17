---
name: verify-declared-minimum-runtime
description: 'Use when a claim rests on a proxy instead of the real target: fetch the declared minimum runtime (`MIN_PYTHON`, MSRV, `engines.node`) and run a legal and illegal case matrix, or probe the real installed CLI, since stubs ignore argv and `--help`.'
---

# Verify code runs on its declared minimum runtime

A file declaring a minimum runtime is making a claim about a machine nobody is sitting at. Static version flags cannot check it, and a test run on the host interpreter proves the opposite half of what is needed.

## The trap

- Static version selectors are partial and their gaps are silent. `ast.parse(src, feature_version=(3, 9))` rejects a `match` statement and a type parameter list, which looks like a gate. It does not downgrade the f-string tokenizer: a backslash inside a replacement field parses clean at `(3, 9)` on a 3.14 host. A real 3.9 rejects it outright.
- The mirror trap looks like diligence: verifying only on the host interpreter. Node position metadata, tokenizer behavior, and error recovery all differ across versions. A detector can be correct on the host and wrong on the floor.

## Procedure

1. Fetch the real runtime: `uv python install 3.9`, `rustup toolchain install 1.75`, `nvm install 18`. This costs seconds, while reasoning about the old runtime costs a defect.
   mode installed-binary-input: when the claim is about an installed CLI instead of a language runtime, the real target is the binary itself, and the trap is a test suite whose fake writes a canned response and ignores argv. Confirm that premise before probing, for example by locating PATH fakes with `grep -rn "PATH=" --include="*.test.*" . | head` and checking stubbed spawns or recorded fixtures; if the fake never inspects `$@` or `process.argv`, every argv-level bug is invisible to the suite, so assume nothing is covered. Probe the exact argv the source builds against the real parser; argument parsing happens before any network or auth, so this is fast and needs no credentials: `echo "probe" | timeout 30 <cli> <exact args from source> 2>&1 | head -5`. Output like `unexpected argument '--x' found` confirms the defect, while auth, quota, or network errors mean argv was accepted and parsing is fine. A fail-open wrapper (`if (!result) return undefined`) turns a rejection into an empty result, so the feature is off, not degraded; its severity is critical, not medium, because it is entirely inert, not partly working: state which gates or paths went silent. Then close the hole that hid it: extract the argv into an exported builder and guard every long flag against the CLI's own help output, skipping when the binary is absent:

   ```ts
   test("every long flag is accepted by the installed CLI", () => {
       const help = spawnSync("<cli>", ["<subcmd>", "--help"], { encoding: "utf8" });
       if (help.error || help.status !== 0) return; // not installed: skip, do not fail
       for (const flag of args.filter((a) => a.startsWith("--"))) {
           expect(help.stdout).toContain(flag);
       }
   });
   ```

   Filter to `--` prefixes (short flags rarely appear verbatim in help; match them against the help's own `-x, --xlong` pairs), check `cli sub --help` rather than top-level help, and fix every surface sharing the argv in one change.
   Version drift matters: the guard asserts against whatever is installed now, so a CI image with a different CLI version can legitimately disagree; treat that as signal rather than flake.
2. Build a case matrix, legal and illegal both, every case naming its expected verdict. Include the constructs the floor rejects and the constructs the floor accepts that a naive check would flag. A detector firing on legal input is as broken as one missing illegal input.
3. Run every candidate detector against every case on every runtime. Report wrong verdicts per detector and per runtime rather than a single pass or fail. Expect a nonzero count somewhere: that is the point of the matrix.
4. Compose rather than choose, giving each detector the region where it is authoritative:
   ```python
   try:
       tree = ast.parse(text, feature_version=MIN_PYTHON)
   except SyntaxError as e:
       # Below the floor the interpreter rejects the construct itself,
       # so this branch is the whole answer.
       return [e.lineno or 0]
   if sys.version_info < (3, 12):
       # Position metadata is unreliable here and the parse above spoke.
       return []
   # ...precise check that needs reliable positions...
   ```
5. Keep the matrix as fixtures and run them on every invocation, not once during development. Cases that only ever ran in a scratch buffer protect nothing.
6. Mutation-verify per runtime: break each branch and confirm a fixture fails, recording which runtime catches which flip. A flip caught on only one runtime is normal and worth recording: it proves that branch is load-bearing exactly there. The confirm-red loop is `prove-test-fix-not-just-green`; for the installed CLI the same loop reintroduces the rejected argv and confirms the new `--help` guard fails before passing again.

## Vacuous fixtures

- A fixture that bypasses the protected path. A newline-handling test passing text straight to the comparison function never crosses the loader where the protection lives, so restoring the unsafe loader still passes. Write the file to disk and read it back through the real entry point.
- A fixture whose input is malformed for the parser. A one-line `<tag>body</tag>` handed to a whole-line-anchored parser builds no section at all, so the fixture asserts nothing. When a fixture fails, first ask whether the fixture is wrong before changing the code.
- A check that passes vacuously on an empty set: `all(... for c in [])` is `True`, so guard with `bool(collection) and all(...)`.

## Contributor-machine safety

- A gate inspecting files outside the repository must skip when they are absent, not fail: their absence is normal on a fresh clone.
- Apply the skip to every mode: making audit mode skip while a strict self-test mode asserts presence reintroduces the block through the second hook. Verify by running the whole suite under a temporary `HOME` and confirming every mode exits 0.
- Never hardcode an absolute path containing a username: it resolves to nothing elsewhere and the targets vanish without a message. Derive from `Path.home()`, and define the list once where two gates need it.

## Verify

The matrix runs on the real floor runtime with a recorded wrong-verdict count per detector and runtime, and every detector branch has been watched fail on some runtime. For the installed-CLI mode, the real parser has accepted the exact argv built in source and the `--help` guard has been watched fail. State the proof layer explicitly: argv acceptance is not a full round trip. If quota, auth, or network blocks a real end-to-end run, report exactly that; a green parse probe is never written up as verified working. Limit claims to argument acceptance unless a real run confirmed the full round trip.

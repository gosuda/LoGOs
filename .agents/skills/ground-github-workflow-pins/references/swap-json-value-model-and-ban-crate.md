---
name: swap-json-value-model-and-ban-crate
description: "Use when replacing a JSON serialization crate used as a value model, such as serde_json moving to sonic-rs or simd-json, or any Deserialize-bearing type swap, and enforcing the removal with a cargo-deny ban. Prove ordering, duplicate-key, numeric-precision, and comment-only-edit behavior empirically."
---

A value model swap is not a parser swap. `Deserialize` behavior, key ordering, duplicate-key resolution, and numeric precision are load-bearing in ways the type system does not show.

## Procedure

1. Separate parser usage from value-model usage before planning. Grep for the type alias, not the crate.
   ```sh
   grep -rn 'Value as Json\|serde_json::Value' --include='*.rs' .
   ```
   Count sites by role: struct fields are the value model, `to_string` and `from_str` are the serializer. Pattern matches such as `Json::Array(..)` and `Json::Null` cost the most. Replacement crates use an opaque struct plus a `ValueRef`-style borrowed enum, so each match needs rewriting.
2. Prove ordering behavior empirically before designing. Never trust docs, changelogs, or repo notes on key ordering. Build a throwaway crate with non-alphabetical keys, because alphabetical fixtures hide hash-map reordering.
   ```rust
   let mut o = Object::new();
   for k in ["zebra","apple","mango","kiwi","banana","cherry"] { o.insert(&k, 1); }
   println!("constructed: {}", to_string(&Value::from(o))?);
   let parsed: Value = from_str(r#"{"zebra":1,"apple":1,...}"#)?;
   println!("parsed:      {}", to_string(&parsed)?);
   ```
   Probe number formatting (`36`, `36.0`, `1e21`, `-0`), duplicate-key parse behavior, and which duplicate `get` returns.
   A constructed value may be hash-backed while a parsed value keeps document order. If so, do not build ordered objects by mutation: write ordered JSON text with an ordered `Serialize` impl or a hand-written writer. Then parse it back.
3. Expect the internally-tagged-enum failure. Symptom: `data did not match any variant of untagged enum X`, or the same for `#[serde(tag = "k")]`, on valid input.
   Cause: Serde always buffers internally-tagged and untagged enums into `Content` before reading the tag. A `Deserialize` using a private token such as `deserialize_newtype_struct(TOKEN, ..)` cannot replay from that buffer. `serde_json::Value` survives only because it uses `deserialize_any`. Tag position is irrelevant, so do not reorder keys.
   Bisect with a probe crate depending on the real crate by path, feeding one plan or document per candidate field type until one fails.
   Fix: a newtype whose `Deserialize` runs `deserialize_any` with a visitor writing JSON text in visit order, then parses once. This also satisfies the ordering proof in step 2. Wire per field:
   ```rust
   #[serde(deserialize_with = "wire::json")]           // T
   #[serde(default, deserialize_with = "wire::json_opt")] // Option<T>
   #[serde(deserialize_with = "wire::json_vec")]      // Vec<T>
   #[serde(deserialize_with = "wire::json_pairs")]    // Vec<(T, U)>
   ```
4. Audit numeric comparison in every harness that diffs two JSON trees. A tolerance added for one formatting difference silently weakens every other comparison.
   Symptom, caught by review: `as_f64` coercion applied to an entire reply makes distinct integers above 2^53 (`9007199254740992` vs `9007199254740993`) compare equal, so a real divergence passes.
   Rule: compare integral numbers exactly (`as_i64`/`as_u64` widened to `i128`), and apply an ULP tolerance only to floats, where the reference formatter's digit count legitimately differs. Cover all three cases: exact integers, one-ULP floats, and a nested reply that mixes them.
   ```rust
   if reference.is_number() && candidate.is_number() {
       if let (Some(l), Some(r)) = (integral(reference), integral(candidate)) { return l == r; }
       if let (Some(l), Some(r)) = (reference.as_f64(), candidate.as_f64()) { return within_one_ulp(l, r); }
   }
   ```
5. Collapse the special cases the swap exposes. Look for dead structure:
   - A serialize-then-reparse round trip that only crossed the old or new type boundary. Delete it, but check first whether downstream logic depends on pointer identity of the values, which a round trip silently changes.
   - Two writer helpers that now call the same function: merge them.
   - A value-tree builder duplicating an existing ordered `Serialize` impl: make the builder parse the serializer's output instead, and delete the duplicate.
6. Mutation-verify every new guard. A green suite does not prove a guard works. For each guard, break the exact thing it names and confirm the right test fails.
   ```sh
   cp src/plan.rs /tmp/plan.bak
   python3 - <<'PY'
   import pathlib
   p = pathlib.Path("src/plan.rs"); s = p.read_text()
   old = '        #[serde(deserialize_with = "wire::json")]\n'
   assert old in s          # assert: a silent no-op mutation proves nothing
   p.write_text(s.replace(old, "", 1))
   PY
   cargo nextest run 2>&1 | grep -E 'FAIL|Summary'
   cp /tmp/plan.bak src/plan.rs
   ```
   Use the same technique to check whether a proposed new test is redundant. If mutating the code already fails existing tests, do not add it, and record the pointer in a doc comment instead.
7. Prove the cargo-deny ban is load-bearing. `bans ok` on a graph without the crate proves nothing. Temporarily reinstate the crate and confirm failure.
   ```sh
   cp Cargo.toml /tmp/ct.bak; cp Cargo.lock /tmp/cl.bak
   sed 's|^new-crate = .*|&\nold-crate = "1"|' /tmp/ct.bak > Cargo.toml
   cargo deny check bans 2>&1 | grep -iE 'banned|^bans'
   cp /tmp/ct.bak Cargo.toml; cp /tmp/cl.bak Cargo.lock
   ```
   Expect `error[banned]: crate 'old-crate = X.Y.Z' is explicitly banned`. Config shape on cargo-deny 0.16 and later needs `version = 2`:
   ```toml
   [bans]
   multiple-versions = "warn"   # upstream duplicates should not block
   wildcards = "warn"           # workspace path deps are wildcards
   deny = [{ name = "old-crate", reason = "..." }]
   ```
   `[[bans.deny]]` is graph-wide, so it catches transitive reintroduction, not just direct dependencies. Derive `[licenses] allow` from `cargo deny check licenses` output, never by guessing.
   Run `cargo deny check bans` once before choosing the allowlist: `warning[unmatched-wrapper]` names every direct dependent the list is missing, including ones `cargo tree` hides behind feature unification (`-e features` and `--all-features` are the leak). Never add a first-party crate to `wrappers`: that makes the ban silent for the crate you just migrated.
8. Gate before claiming done. Run each check with an unpiped exit status, because piping through `grep` or `tail` reports the filter's status, not the tool's.
   ```sh
   cargo build --workspace >/dev/null 2>&1; echo "build=$?"
   cargo nextest run --workspace >/dev/null 2>&1; echo "nextest=$?"
   cargo clippy --workspace --all-targets -- -D warnings >/dev/null 2>&1; echo "clippy=$?"
   cargo fmt --all -- --check >/dev/null 2>&1; echo "fmt=$?"
   cargo deny check bans licenses sources >/dev/null 2>&1; echo "deny=$?"
   ```
   Reproduce the repository's own CI spellings too (`scripts/ci-pr.sh` profiles, feature-pinned lanes, and any `cargo deny --no-default-features --features ...` invocation); a plain workspace clippy misses feature-gated crates.
   Rebuild any native or WASM addon before a downstream conformance suite. Package-level builds usually do not recompile the Rust core, so a stale artifact makes the suite pass against old code.
9. Sweep the docs for deleted symbols. Design docs cite functions and line numbers. After removing a public item, grep prose for its name and the old crate, and fix or delete each hit. Prefer a stable behavior statement over a line range that will rot.

## Comment-only edits later in the same tree

If the campaign also strips comments, three traps cost real time:

- Prove every deleted line was a comment, not code. `git diff -U0 -- path | grep -E '^[+-]' | grep -vE '^(\+\+\+|---)' | grep -vE '^[+-][[:space:]]*//'` must be empty, and `git diff --numstat` must show `0` additions. A repository with `diff.external` set (difftastic, delta) prints a non-unified format, so plain `git diff` proves nothing: pass `--no-ext-diff`, placed after the subcommand (`git diff --no-ext-diff -U0`).
- Never regenerate a migrated file from `git show HEAD:`; that silently reverts the swap. Regenerate only files with zero occurrences of the new crate, or filter the current worktree text instead:
  ```sh
  grep -vE '^[[:space:]]*//([^!/]|$)' path > /tmp/x && cp /tmp/x path
  ```
- Keep `// SAFETY:` lines and config-file comments. `undocumented_unsafe_blocks = "deny"` turns their removal into a red clippy lane, and `deny.toml` rationale is the only record of why a ban exists.

## Visitor notes

- Implement `DeserializeSeed` and `Visitor` on the same `&mut String` newtype.
- Cover `visit_i64/u64/i128/u128/f64/bool/str/unit/none/some/newtype_struct/seq/map`.
- Non-finite floats degrade to `null`.
- In `visit_seq` the separator is speculative, so record `out.len()` before pushing `,` and truncate back when `next_element_seed` returns `None`.

## Traps

- `printf 'dep = "1"\n' >> Cargo.toml` appends after the last table, often `[profile.release]`. The dependency is never added, and the ban check passes falsely. Insert into the right table with `sed` or a parser, and restore `Cargo.lock` too.
- Enabling the replacement's sorted-key feature (`sort_keys`, `preserve_order`) changes key order for every existing consumer. Reproduce the old order before enabling it, and state a serialized-digest claim as "stable because sorted", never as "never hashed" — a harness may hash serialized bytes.

## Verify

The five gate commands report exit 0 unpiped. The reinstate probe made `cargo deny check bans` fail with `error[banned]`. Every mutation of a new guard made its matching test fail before the guard was restored. Integer-exact and float-within-ULP comparisons both have a test that fails when the distinction is removed.

---
name: sloplint-adapter-gap-debug
description: "Debug silently-inert rules in the sloplint tree-sitter adapters: schema check, AST dump, wrapper-node unwrap"
---

When a rule never fires for language X in sloplint despite valid syntax, the cause is almost always one of three adapter defects. Diagnose in this order — cheapest first:

1. **Field-name check.** `child_by_field(node, "field")` returns `None` silently when the grammar defines no fields on that node kind. Check `~/.cargo/registry/src/*/tree-sitter-<lang>-<ver>/src/node-types.json` (or `grammars/<grammar>/src/node-types.json` for multi-grammar crates like ocaml) for `fields: {}` — an empty fields object means every `child_by_field` call on that kind is dead. Replace with `first_of_kind(node, &["kind"])` or position-based named_children. Verified instances: Odin `procedure`/`parameter`/`default_parameter` have no fields (fixed 61beec2).

2. **Wrapper-node check.** The node the adapter expects is often wrapped one level deeper in a generic pattern/expression container. Known wrappers: `case_pattern` (Python), `constant_pattern` (C#, Dart), `literal_element` (Go key/value), `expression_list` (Go value), `value_pattern`/`value_name`/`value_path` (OCaml replaces `identifier`). Dump the real parse tree and compare kinds before touching code.

3. **Qualifier-stripping check.** Qualified calls may nest: `member_expression > [receiver, ".", call_expression]` (Odin), `selector_call_expression` variants. `trimmed(cx, func)` then yields only the leaf name. Recover the prefix by slicing `parent.start_byte()..func.end_byte()` when the call is the member_expression's last child — NEVER slice the whole parent (it includes the argument list).

## Dumping an AST

There is no dumper in the tree. Create a throwaway `crates/sloplint-syntax/src/bin/astdump.rs` that takes a path, sets `tree_sitter_<lang>::LANGUAGE` (or `LANGUAGE_OCAML` etc. for multi-grammar crates), and prints `node.kind()` with a source slice per depth level. Delete the file before committing.

## Verification

- Build the real binary: `cargo build -p sloplint` (building `-p sloplint-syntax` alone does NOT relink the CLI — a classic silent-stale trap).
- Probe in a `/tmp` project dir with `env -C`; a leaf dir must be its own project root because root discovery climbs to the repo `.git` and the repo `sloplint.toml` excludes `fixtures/**`.
- Near-miss vs positive: a `near-miss` leaf needs an EMPTY `expected.txt`; never ship a positive dir that can't fire (that's a vacuous pass).
- Thresholds: `complexity/mutable-span` needs span ≥15 lines at Strict; `--strictness strict` applies per-leaf via `--rule '<family>/<rule>'`.

## Do NOT

- Do not fix adapter source from a fixture-writing lane mid-campaign — report `skip: <rule> — <adapter root cause>` with probe evidence and let the source pass own it.
- Do not claim "verified" from `cargo test` alone mid-wave; peer lanes' in-flight leaves pollute the suite. Verify per-leaf with the debug binary, attribute failures by file extension in failure rows (`__c`/`__java` suffixes are stripped from the printed rule filter).

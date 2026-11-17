---
name: fixture-wave-adapter-defect-pass
description: "When parallel fixture workers report adapter-impossible skips, the real fixes are small adapter unwraps (child_by_field on field-less nodes, missing intermediate wrappers like literal_element/expression_list/case_pattern/constant_pattern, dropped effect nodes before -). Verify each fix with a /tmp corpus, commit one adapter per commit."
---

Use when a wave of fixture workers across languages reports rules that "cannot fire" due to adapter behavior. The shared defect shape: the adapter was written against field names or wrapper kinds the grammar does not emit (tree-sitter `child_by_field` returns `None` on anonymous children; `literal_element`/`expression_list`/`case_pattern`/`constant_pattern` wrappers hide the real node; effect keywords like `throws` sit before `->` and get dropped).

Recovery: (1) pull the grammar's `node-types.json` from the registry src dir and diff the adapter's field/kind expectations against real shapes; (2) a `target/debug`-built AST dump binary or the fixture's own binary reproduces the gap on a 5-line `/tmp` project — never inside the repo (root discovery climbs to the lint config and yields files=0, a false negative); (3) fix the adapter with `first_of_kind`/`named_children`/unwrap helpers, not `child_by_field`; (4) commit one language per commit — one concern per commit. Then re-run `cargo test --test fixtures` so changed adapter behavior is judged against every shipped leaf.

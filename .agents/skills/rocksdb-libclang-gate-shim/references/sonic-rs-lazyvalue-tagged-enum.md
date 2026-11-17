---
name: sonic-rs-lazyvalue-tagged-enum
description: "Diagnose and fix \"invalid type: newtype struct, expected any valid JSON value\" when RawJson/LazyValue members sit inside serde tagged enums"
---

## Symptom

`sonic_rs::from_str` on an enum fails with `invalid type: newtype struct, expected any valid JSON value` even though the JSON is well-formed.

## Root cause

serde's `#[serde(tag = "...")]` and `#[serde(tag = "...", content = "...")]` derives buffer variant content through `serde::de::ContentDeserializer`. Raw-value types (sonic_rs `LazyValue`, serde_json `RawValue`, or any type whose `Deserialize` impl decodes `LazyValue` directly — including a hand-rolled `Tagged` helper) deserialize through a private `deserialize_newtype_struct` token that `ContentDeserializer` does not recognize. The member never sees raw bytes; decode dies inside the buffer.

This is **transitive**: an enum is broken if any member's type, anywhere in its subtree, touches `LazyValue`. Example chain that fails: `UpdateKind::Tree(TreeDelta) → EntryView.kind: EntryKind → content: Vec<Block> → Block::Reasoning.replay: RawJson`.

## Detection

Grep for `RawJson`/`LazyValue` field types, plus any type with a manual `Deserialize` impl that calls `LazyValue::deserialize` or `to_object_iter` (e.g. `Tagged::decode`), nested inside a `#[serde(tag)]`/`#[serde(tag, content)]` enum. Derived tagged enums that currently "work" but hold such members are latent bugs — tests only fail when a raw-carrying variant is decoded.

## Fix pattern

1. Top-level decode through a raw tagged carrier: deserialize `LazyValue`, scan members once for the discriminator, keep the whole raw text.
2. Per-variant fields decode via `sonic_rs::from_str(tagged.raw())` into plain wire structs — a fresh real deserializer, so nested `RawJson`/`Tagged` members work.
3. For catch-all surfaces (`#[serde(other)]`), use a lenient scan that returns the tag text without an allowlist and maps unknown tags to the catch-all variant.
4. Keep the `Serialize` derive and serde attributes on the enum; they serve `Serialize` and schema generation. If a private mirror enum exists only for `schemars`, mark it `#[expect(dead_code)]`.
5. Add one decode test per converted variant asserting byte-exact preservation of raw members — the defect is silent (test-less) until a raw-carrying variant is exercised.

## Gotchas

- `LazyValue::new` is private in sonic-rs; obtain values only via `LazyValue::deserialize` or `to_object_iter`/`to_array_iter` items.
- `LazyValue` accessor methods (`as_str`, `as_u64`, `as_raw_str`) borrow `self` — store the whole `LazyValue`, never the borrowed result of an accessor.
- Plain members inside derived tagged enums (nested plain structs, nested plain tagged enums, scalars) are unaffected — only raw-access members break.

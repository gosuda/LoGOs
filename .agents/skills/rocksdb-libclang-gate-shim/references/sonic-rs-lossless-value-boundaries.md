---
name: sonic-rs-lossless-value-boundaries
description: Use when sonic-rs Value conversions round large integers or expose LazyValue placeholder objects; not for serde tagged-enum decode failures.
---

# Preserve opaque JSON through sonic-rs Value

Verified with sonic-rs 0.5.10 without global `arbitrary_precision`. Recheck the installed source for other versions.

1. Identify actual DOM boundaries in both directions: server input, result/update output, client input and parameter output, and protocol-specific adapters. Do not fix only one payload type.
2. Parse opaque numbers without rounding, and retain full-input validation:

```rust
fn parse_value_lossless(text: &str) -> Result<sonic_rs::Value, sonic_rs::Error> {
    let mut decoder = sonic_rs::Deserializer::from_str(text).use_rawnumber();
    let value = decoder.deserialize()?;
    decoder.end()?;
    Ok(value)
}
```

A plain Value parse can round `18446744073709551617` to `1.8446744073709552e+19`. The inherent `deserialize()` alone accepts a valid prefix; `end()` must reject concatenated JSON and trailing garbage. Preserve strict UTF-8 conversion at byte boundaries.

3. Audit control-id access and numeric equality before changing DOM representation. Raw-number nodes support `as_i64` and `as_u64`, but representation-sensitive logic needs inspection.
4. Convert typed values carrying RawJson/LazyValue members through exact text before constructing a Value:

```rust
fn encode_value_lossless<T: serde::ser::Serialize>(
    value: &T,
) -> Result<sonic_rs::Value, sonic_rs::Error> {
    parse_value_lossless(&sonic_rs::to_string(value)?)
}
```

The direct `sonic_rs::to_value` adapter does not recognize the LazyValue token used by RawJson. It can emit a `$sonic_rs::LazyValue` placeholder object instead of the payload. Reuse one conversion owner and preserve caller error mappings; do not add text round-trips at unaffected sites.

5. Distinguish RawJson from an already-parsed Value raw-number node. In 0.5.10 the latter uses the recognized `$sonic_rs::private::JsonNumber` token and survives `to_value` and `json!` expression leaves. Do not rewrite compositions based only on the macro's callee; inspect the concrete serializer chain.
6. Prove behavior at real consumer boundaries: large-integer status/tool-argument round-trip, typed raw-answer rendering, object-to-null transition, control ids, and trailing-garbage rejection. A wrong JSON pointer or a zero-test Cargo filter is not a failing baseline. Observe failure before the fix and passing behavior afterward without changing the input.

Evidence for this procedure: numeric and typed-placeholder regressions separately failed before the repair; all 276 dal-wire tests passed after it. This is not proof for another version or project.

For RawJson inside serde tagged-enum deserialization buffers, use `sonic-rs-lazyvalue-tagged-enum`; that is a separate defect.

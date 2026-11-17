---
name: ast-edit-struct-literal-traps
description: "Use when an ast_edit codemod rewrites struct literals, adds fields to struct types, or stages a rewrite whose preview shows unexpected sites. Covers the trailing-comma duplication defect, definition-vs-literal pattern gaps, and the post-apply verification sequence."
---

ast-grep patterns match EXPRESSION-position struct literals only. A field-addition rewrite (`ChainHandles { $$$FIELDS }` -> `ChainHandles { $$$FIELDS, new_field: init }`) never touches the struct DEFINITION, the destructuring patterns, or the `Self { .. }` reassembly inside `from_handles`-style constructors. Plan those edits separately.

## The trailing-comma duplication defect

`$$$FIELDS` captures the last field WITH its trailing comma, so the template's own comma produces `network,,` at EVERY literal site. Verified 5/5 sites on one run. `,,` is never valid Rust anywhere (tuples are `(a, b)`), so a bulk `sed -i 's/,,/,/' <files>` is safe after a `grep -rn ",,"` census that shows only the defect lines. Check the preview's diff for a doubled comma before writing `xd://resolve`.

## The definition-vs-literal gap sequence

After the literals carry the new field, compile and read the errors in order; each names the next edit site:

- `E0026 struct does not have a field named X` pointing at a `{ X, }` line inside a DESTRUCTURE = the struct DEFINITION lacks the field. Add the `pub x: T` declaration there.
- `E0609 no field X on type &Arc<Context>` = the accessor type FLATTENS its fields from an inner handles struct, so the flattened type needs its own copy of the field, and every constructor literal initializing that type needs the init line.
- A `from_handles`-style function that destructures field-by-field and reassembles `Self { .. }` needs the field added in BOTH the destructure pattern (as `x,`) and the reassembly (as `x,` shorthand, reusing the bound name — no re-initialization).
- When N constructor literals share an identical tail, anchor each edit on the unique doc comment or next item AFTER its closing brace; a shared tail string is ambiguous and the edit tool rejects it at the 95% similarity threshold.

## Field-wiring checklist (one field, many sites)

1. ast_edit the literals (expect the double comma).
2. Fix the commas; verify with a zero-count `grep -rn ",,"`.
3. Add the struct definition's declaration.
4. Add the flattened type's declaration if the accessor type copies fields.
5. Init the field at EVERY constructor literal (count them: `grep -c "TypeName {"` minus the definition).
6. Carry the binding through any destructure-plus-reassembly constructor.
7. Derive the init value from the one real owner (a shared handle), and make the production wiring pass the owner's handle while test constructors default it.

## Post-apply verification sequence

Write `xd://resolve` before ANY other tool (the pending proposal gates the whole toolset). Then `cargo fmt` (the template's line breaks always drift), then one `cargo check` for the error sequence above, then the gate. Read the ast_edit preview's "Parse issues" section: failures on non-code files (JSON fixtures, corpus data) are inert noise, but a parse issue on a REAL source file means the pattern matched nothing there.

## Atomic-field traps (same session, same class)

- A `&str` map key that is already `&str` must not get `.as_str()`; that is the unstable `str_as_str` (E0658) on the key type the map API hands the closure.
- `sonic_rs::Value::as_object_mut` is a TRAIT method (`sonic_rs::JsonValueMutTrait`); without the import the error is E0599 "no method named `as_object_mut`", which reads like a wrong API rather than a missing import.
- When the field crosses into JSON responses typed by an EXTERNAL crate with a strict decode, emit it as an extension key on the wire and project the pinned wire-key set at the single typed-decode owner, instead of trying to extend the external struct.

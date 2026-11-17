---
name: pydantic-reserved-field-name-alias
description: 'Use when a Pydantic v2 field named `schema`, `copy`, `dict`, `json`, `validate`, or `construct` triggers pyright `reportIncompatibleMethodOverride` or a `UserWarning` shadow warning at class creation. Alias the attribute back to the wire key. Not for nested dict traversal type errors. Use pyright-strict-nested-dict-traversal.'
---

# Alias a reserved Pydantic field name

A Pydantic v2 model field named `schema`, `copy`, `dict`, `json`, `validate`, or `construct` triggers two failures. Under pyright strict the model fails the gate with `error: "schema" overrides method of same name in class "BaseModel" with incompatible type` (`reportIncompatibleMethodOverride`). Class creation also emits `UserWarning: Field name "schema" shadows an attribute in parent "BaseModel"`.

## Procedure

1. Rename the Python attribute to a non-colliding name and alias it back to the wire key.
   ```python
   from pydantic import BaseModel, ConfigDict, Field

   class Draft(BaseModel):
       model_config = ConfigDict(populate_by_name=True, serialize_by_alias=True)
       attribute_schema: InnerSchema = Field(alias="schema")
   ```
2. Set `alias="schema"` to use one alias for validation and serialization.
3. Set `serialize_by_alias=True` on Pydantic 2.11 and later so `model_dump(mode="json"|"python")` emits the key `schema`.
4. Set `populate_by_name=True` so construction accepts both `Draft(schema=...)` and `Draft(attribute_schema=...)`.
5. Do not re-specify parent keys in `model_config`. The child config merges with a parent's config, so frozen, strict, and `extra=forbid` are preserved.
6. Access the value as `self.attribute_schema` in validators and other code.

## Traps

- A `# pyright: ignore[reportIncompatibleMethodOverride]` comment leaves the runtime `UserWarning` firing on every import.
- Renaming the wire key and dropping the alias changes the serialized contract.

## Verify

Pydantic behavior is version-sensitive, so run this check before trusting the fix.

```bash
uv run python -c "
import warnings; warnings.simplefilter('error')
from pydantic import BaseModel, ConfigDict, Field
class D(BaseModel):
    model_config = ConfigDict(populate_by_name=True, serialize_by_alias=True)
    attribute_schema: int = Field(alias='schema')
d = D(schema=1)
assert d.model_dump()=={'schema':1}
assert D(attribute_schema=2).attribute_schema==2
print('ok, no warning')
"
```

The command prints `ok, no warning` and the warning filter raises nothing.

---
name: propagate-doctrine-block-without-escape-corruption
description: 'Use when propagating a text block between files with re.sub or any escape-interpreting replacement: backslash sequences in doctrine, prompts, or config silently become control characters that no style, whitespace, or token gate catches. Not for extracting plan-mandated byte literals. Use execute-byte-exact-plan-literals.'
---

# Propagate a text block without escape corruption

Replacing a whole block across carriers with `re.sub` interprets every backslash escape inside the replacement string. The corruption passes every style, token, and carrier-identity gate, so assert structure at write time. The ODIN doctrine cascade is the named example.

## The defect

- A body containing the literal four characters `` `IFS=$'\n\t'` `` lands in the file as a real newline and a real tab. One logical line splits into three physical lines, and a tab appears in a file that has none.

```python
re.compile(rf"^<{tag}>$.*?^</{tag}>$", re.S|re.M).sub(f"<{tag}>{body}</{tag}>", text, count=1)
```

- `re.sub` interprets escape sequences in the replacement string only.

## Why every gate misses it

- A token census passes because the tokens are all still present.
- Segment counts, per-line phrase probes, a prose voice gate, and the full pre-commit suite including trailing-whitespace and mixed-line-ending checks all pass. A real tab mid-line is not trailing whitespace, and a real newline inside a backtick span is not a line-ending anomaly.
- A byte-identity carrier gate across nine files passes too, because every carrier received the same corruption and they agreed.
- The only gate that catches it is a byte-level structural assert.

## Procedure

1. Wrap the propagation in a function replacement so the body lands unprocessed:

```python
def replace_block(text, tag, body):
    return re.compile(rf"^<{tag}>$.*?^</{tag}>$", re.S|re.M).sub(
        lambda m: f"<{tag}>{body}</{tag}>", text, count=1)
```

2. Assert structure inside the apply step, not in a separate cell. A repair that fixes the bytes but leaves the propagation path unchanged lets the next edit reintroduce the same corruption.

```python
L = block(text, "languages")
assert len([x for x in L.split("\n") if x.strip()]) == EXPECTED_LINES
assert text.count("\t") == 0
assert sorted(set(re.findall(r"\\.", L))) == ["\\n", "\\t"]
for span in ("`IFS=$'\\n\\t'`", "`printf '%s\\n'`"):
    assert span in text
```

3. Use `str.replace` for whole-block moves when no pattern is needed. Only the regex replacement string is escape-interpreting.

## Detection after the fact

- Extract the block before and after and compare non-empty line counts. A split shows up as inserted lines whose text is a fragment ending or beginning mid-backtick.
- `sorted(set(re.findall(r"\\.", block)))` going from `['\\n', '\\t']` to `[]` is the confirmation.

## Verify

- The assert block runs inside the apply step and passes on the propagated text.
- The escape-set probe returns exactly `['\\n', '\\t']`, and the non-empty line count matches `EXPECTED_LINES`.

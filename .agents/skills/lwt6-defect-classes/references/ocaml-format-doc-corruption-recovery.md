---
name: ocaml-format-doc-corruption-recovery
description: 'Use when ocamlformat or dune fmt or dune build @fmt corrupts or duplicates doc comments in .mli files, with misplaced documentation comments (warning 50) pre-commit failures or a suggestion to set comment-check=false. Covers recovery, prevention via warning 50, and citing gate evidence from measured logs only.'
---

# OCaml format-gate corruption recovery

Use when `dune fmt` / `dune build @fmt` / ocamlformat has touched doc comments in `.mli` files: duplicate doc blocks, misplaced `(** ... *)`, "misplaced documentation comments (warning 50)" pre-commit failures, or a suggestion to set `comment-check=false`.

## The trap

- `dune build @fmt` without promotion only reports; corrections land via `dune fmt` (auto-promote). A green-looking `@fmt` run can still leave un-promoted corrections that fail a later gate.
- Setting `comment-check = false` (or `comment-check=false`) in `.ocamlformat` does NOT disable the check safely: with ambiguous doc comments, ocamlformat prints the doc in BOTH candidate positions and promotion writes that into the source. Result: a floating duplicate of the preceding item's doc wedged before the next item, so the next item gets the wrong pre-attached doc AND keeps its own. Valid OCaml, `@fmt` green, tests green: silent wrong contract in odoc output. Nothing gates it.
- `.ocamlformat` rejects the short form `no-comment-check = true` ("only accepted on command line"); use `comment-check=false` if you must, but prefer fixing the real markup.

## Recovery procedure

1. Find every corrupted site (duplicated doc blocks across the whole tree):

```python
import glob, re
pat = re.compile(r'\(\*\*.*?\*\)', re.S)
for f in glob.glob('**/*.mli', recursive=True):
    if f.startswith('_build'): continue
    src = open(f).read()
    docs = [(m.start(), m.group(0)) for m in pat.finditer(src)]
    for i in range(1, len(docs)):
        gap = src[docs[i-1][0]+len(docs[i-1][1]):docs[i][0]]
        if docs[i-1][1] == docs[i][1] and gap.strip() == '':
            print(f, src.count('\n', 0, docs[i][0]) + 1)
```

Also scan `*.ml`. Expect zero hits after the fix.

2. Delete the floating duplicate (second copy + the blank-line gap before it), keep the post-attached doc.
3. Revert the `comment-check` knob from `.ocamlformat`. Re-run `dune build @fmt`; fix any remaining genuinely invalid odoc markup (an unclosed `[...]` code span, e.g. `[ESC \]` where `\]` escapes the closer, reads as "End of text is not allowed in '[...]'" at end of line; reword to plain words or escape the backslash).
4. Land as `git commit --fixup=<owning commit>` per file group, then autosquash (`git -c core.hooksPath=/dev/null rebase -i --autosquash <base>` with `git stash push -- AGENTS.md` first if the tree holds an unstaged deletion; rebase replays without hooks, so re-run the full gate after).
5. Prevent recurrence: enable warning 50 (ambiguous docstrings) as an error. Measure first: lift every dune `-w +a-...` subtraction and drop `-warn-error` for one pass, count classes (`grep -o 'Warning [0-9]*'`), then re-enable only classes with zero findings. Enabling 50 after a clean-up cost nothing and gates the exact corruption class.

## Evidence habits that go with it

- Never trust a suite count or name from memory: extract per-suite counts from the gate log (`awk '/^Testing/{s=$2} /Test Successful/{...}' log`) and cite only what appears.
- "Literal command in the doc" is not acceptance evidence: verify the mechanism the doc names actually exists in code (`grep -r THE_ENV_VAR`; if it only appears in the doc, fix the doc, not the code).
- Theme/color assertions must discriminate: if two themes share a value, the assertion proves styling, not selection, so pin the value that differs and its negative.

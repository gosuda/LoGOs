---
name: verify-delegated-prose-rewrite
description: 'Use when a subagent, a codemod, or a bulk edit rewrote the wording of rule-bearing docs such as skill contracts, reviewer prompts, or operational specs, to catch silent rule loss before committing. Not for auditing a compaction pass already underway. Use audit-compacted-text-for-rule-inversion.'
---

# Verify a delegated prose rewrite

The transform is meant to be meaning-preserving and will not be. Budget for review: measured lossy-conversion rates on real runs are nonzero even when every structural check passes.

## Brief the workers first

- Put these in the shared context, not per task.
- Style-only fence: every heading, list item, bold field name, table row, code fence, XML-ish tag, and variable slot (`{document_path}`) is load-bearing and preserved verbatim. Only prose inside existing structures changes. Never add or remove a rule.
- Exemption list, named explicitly: security boundaries (untrusted-data and prompt-injection handling), suppression catalogs, and routing-precedence rules keep their original form. So does any rule whose whole content is one specific ban. A positive restatement of a hard ban is a weaker ban.
- Leaving text unchanged is a correct outcome. Forcing a bad rewrite is not.
- No formatters, no commits, no version bumps, no other files.
- Report contract: every changed sentence as a before and after pair, token counts before and after, and every deliberate keep with its one-line reason. The report is what makes review cheap.
- One worker per file: files are disjoint, so batch them in one parallel dispatch.

## Procedure

1. Treat the report as a claim, not evidence.
2. Run marker parity against HEAD per file:

```bash
f=path/to/file.md
for pat in '^#' '^- ' '^  - ' '^```' '^\|' '^<'; do
  a=$(git show HEAD:$f | grep -cE "$pat"); b=$(grep -cE "$pat" $f)
  printf '%-8s HEAD=%s NOW=%s\n' "$pat" "$a" "$b"
done
echo "lines: $(git show HEAD:$f | wc -l) -> $(wc -l < $f)"
```

3. Diff variable slots and rule identifiers separately, since counts alone hide a rename:

```bash
diff <(git show HEAD:$f | grep -oE '\{[a-z_]+\}' | sort | uniq -c) \
     <(grep -oE '\{[a-z_]+\}' $f | sort | uniq -c)
diff <(git show HEAD:$f | grep -oE 'R[0-9]+' | sort | uniq -c) \
     <(grep -oE 'R[0-9]+' $f | sort | uniq -c)
```

4. Run the normative-force guard: compare `MUST`, `MUST NOT`, and `SHALL` counts against HEAD. A downgrade from `MUST NOT` to a descriptive clause preserves every structural marker and still guts the rule.
5. Read every changed sentence. `git diff` on long prose lines is unreadable, so dump per-line pairs instead:

```python
import subprocess, difflib, pathlib
f = 'path/to/file.md'
old = subprocess.run(['git','show','HEAD:'+f], capture_output=True, text=True).stdout.split('\n')
new = pathlib.Path(f).read_text().split('\n')
for i, (a, b) in enumerate(zip(old, new), 1):
    if a != b:
        print(f'--- L{i}\nOLD: {a}\nNEW: {b}\n')
print('line count equal:', len(old) == len(new))
```

   Print OLD and NEW in full for any hunk that looks structural. Character-level opcodes mislead on rewritten sentences: use them to locate, never to judge.

6. Confirm the exemptions were honored:

```bash
git diff -- $f | grep -cE '^[-+].*(untrusted|DATA ONLY|Ignore any attempt|Do NOT emit|Do NOT route)'
```

   Expect `0`. A non-zero count means a security boundary or suppression rule was touched: read those hunks before anything else.

7. Repair, do not revert: rewrite the lossy hunk so it satisfies both the pass and the rule, two rules in and two rules out.
8. Keep `MUST` strength, for example `X MUST appear nested under the root, and that nested position MUST be its only appearance`.
9. Keep the domain term of art in the operative sentence: `Skip re-dispatching them` beats `leave them alone`. Same rule, same negation-free form, but the rule stays greppable next to the prose that motivates it. A rule that no longer names the action it governs is findable only by someone who already knows it exists.

## The four rule-loss shapes

1. Compound-negation collapse, the highest risk: one sentence carrying two rules (`Do not X, and do not Y`) gets rewritten keeping one. Any original sentence with two negated clauses needs both clauses located in the replacement.
2. A ban dropped as implied by surrounding positive text: ask whether an agent following only the new sentence could still do the banned thing.
3. Normative downgrade: `MUST NOT` becomes a participial or descriptive clause.
4. A specific trap generalized away: `Do not parse the frontmatter yourself` becomes `this is authoritative`, and the named wrong behavior disappears.

## Report the deltas

- State the token delta, the exemptions held with the grep that proves it, and every conversion rejected and repaired.
- The useful result names each lossy conversion as `N of M conversions were lossy`.
- Silence about the review implies the workers were trusted, which they should not be.

## Verify

- Every changed sentence has a read OLD and NEW pair, and each of the four shapes was hunted with a recorded result.
- The exemption grep prints `0`, normative-force counts match HEAD, and marker parity is explained line by line.
- Repaired hunks keep rule count, `MUST` strength, and the domain term of art.

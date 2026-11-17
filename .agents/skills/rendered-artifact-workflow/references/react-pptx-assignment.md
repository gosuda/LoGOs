---
name: react-pptx-assignment
description: "Use when implementing the weekly React PPTX assignment in the target app with verification."
---

# Implement the weekly React PPTX assignment

Repeatable workflow for weekly React lecture-slide assignments (react_NN.pptx → my-app).

## Locate the deck

- `**/*.pptx` glob often finds nothing from `my-app/` cwd. Check parent dir (`/home/alpha/learn/react_basic/`) directly.
- Deck path pattern: `../react_02.pptx` relative to `my-app/`.

## Extract full text

- Use `uvx --from "markitdown[pptx]" markitdown ../react_NN.pptx` (pip/markitdown not installed; uvx works).
- First get slide count: pipe through `grep -n "Slide number"` and `wc -l`.
- Then read all slides in chunks: `sed -n '1,310p'`, `'310,660p'`, etc. Never implement from a partial read.

## Identify graded deliverables

- Look for `src2-1`, `src2-2`, `src2-3`, `src2-4` style markers and `[실습 문제]` / `[작성 조건]` blocks.
- Record verbatim conditions: variable names, ternary text, key requirements, wrapper requirements.
- Record grammar demos that must also show: className/htmlFor/maxLength, style={{}}, self-closing tags, {expr}, map() vs for+push, Fragment, arrow-function forms.

## Note traps before coding

- `key={student.id}` vs `key={index}`: a graded slide may demand id while teaching slides use index. Do not copy the index form into the graded demo.
- `src="profile.jpg"` has no local asset (repo has only hero.png/vite assets). Use a remote placeholder or an existing asset so the build passes.
- `alert()` in slides → replace with a useState message update. No alert() in final code.
- Student name: 송민석 in header h1, student line, and footer.

## Implement (extend, never rewrite prior weeks)

- Never touch `src/index.css`, `src/main.tsx`, or prior-week demo components.
- New demos → new files in `src/components/` with exact named exports.
- `src/App.tsx`: update header course/title + footer week range only; keep all prior sections verbatim; append new `section.demo.demo-w2-*` with h2.
- `src/App.css`: append new rules only; distinct left-accent per new section matching the existing card pattern.
- Korean UI text. Typed props/state. No unused imports. No new dependencies.

## Verify

- `pnpm build` (tsc -b && vite build) must pass.
- Smoke test: `pnpm preview --port 4173 --strictPort`, then grep the built JS bundle in `dist/assets/` for name + each graded keyword (합격/불합격/src2-x etc.). Stop the preview afterwards.
- Fix small text mismatches (e.g. 학생입니다. vs 재학 중...) with a surgical edit before rebuild.

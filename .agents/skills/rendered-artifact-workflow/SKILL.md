---
name: rendered-artifact-workflow
description: "Rendered artifact verification and document quality assurance: covers CJK Markdown to PDF conversion via headless Chromium, Mermaid diagram rendering and SVG linting, nomnoml and D2 diagram proofing, multi-page layout overlap checks, and text-fitting renderer canvas validation. Also covers React PPTX assignment builds and theme-study units with Beamer and LuaLaTeX slide decks."
---

# Render CJK documents and prove diagrams headlessly

Three operations share the headless Chromium browser tool and the poppler tools. Revalidate every prerequisite at runtime instead of trusting a previous run.

## Shared prerequisites

- `browser` (headless Chromium) is required because `page.pdf()` is headless-only.
- The poppler tools `pdfinfo`, `pdffonts`, `pdftotext`, and `pdftoppm` come from `poppler-utils`, checked with `command -v pdfinfo`.
- For the CJK conversion, check `fc-list :lang=ko family` (or `:lang=ja`, `:lang=zh`) before writing CSS. With no CJK family, stop and ask the user to install one such as `fonts-noto-cjk`, because otherwise the output is tofu.
- Noto CJK usually lives under `/usr/share/fonts`, but never hardcode the path and confirm the family name that fontconfig returns.

## Procedure

1. Convert Markdown to HTML. With no markdown library installed, write a targeted Python converter. Cover ATX headings, GFM tables (`| ... |` plus `|---|`), fenced code, blockquote `>`, `-` lists, and inline bold, code, and links. Escape code blocks and inline code with `html.escape`, and tokenize inline text by backticks (odd count is code, even is markdown).
2. Wrap the HTML in print CSS. Key rules: `@page { size: A4; margin: 18mm 16mm 16mm; }`, body `font-family` `Noto Sans CJK KR` with `word-break: keep-all` and `overflow-wrap: anywhere`, mono font `Noto Sans Mono CJK KR`, `pre code { white-space: pre-wrap; }`, `pre { overflow: hidden; }`, exact print color adjust, `tr { break-inside: avoid; }`, and `h2/h3 { break-after: avoid; }`.
3. Use the fontconfig family name in CSS, never `@font-face`. A `.ttc` collection bundles KR, JP, SC, and TC faces, and `@font-face` on a `.ttc` cannot select the KR face. Chromium resolves fonts via fontconfig. No remote Google Fonts.
4. Render through headless Chromium:
   ```js
   await tab.goto('file:///abs/path/report.html', { waitUntil: 'networkidle0' });
   await tab.evaluate(async () => { await document.fonts.ready; return true; });
   await page.pdf({ path: '/abs/path/report.pdf', printBackground: true, preferCSSPageSize: true });
   ```
   `preferCSSPageSize: true` honors `@page`, and `printBackground: true` keeps colored fills.
5. Keep the `.md` as source and delete the `.html` intermediate after rendering unless it must stay browser-viewable.

## Image proof by screenshot

1. Open a tab: `browser action=open name=svg`.
2. Render and capture with absolute `file://` paths, because SVGs render standalone:
   ```js
   const base = 'file:///abs/path/to/assets/';
   await tab.goto(base + 'diagram.svg', { waitUntil: 'load' });
   await tab.screenshot();           // image block — look at it
   ```
   Batch `goto` and `screenshot` pairs in one run. Use `tab.screenshot({ fullPage: true })` when the diagram exceeds the viewport.
3. Assess labels, legibility, occlusion, overlap, colors, and background.
4. Close: `browser action=close name=svg`.
- Report the `inspect_image` failure via `report_tool_issue`: it is a workaround, not a fix.
- For nomnoml, D2, or graphviz output, cross-check the source (`.noml`, `.d2`) and grep the `.svg` for stroke hexes. The screenshot confirms layout, and the source confirms structure and palette.

## Diagram and PDF proof

1. Run the deterministic SVG text-overlap check, no vision needed. Naive `<text x= y=>` comparison gives false positives because nomnoml and D2 nest texts under `<g transform="translate(tx,ty)">`, so accumulate parent translates while walking the tree:
   ```python
   import re, xml.etree.ElementTree as ET
   TR = re.compile(r'translate\(\s*([-\d.]+)[ ,]+([-\d.]+)\s*\)')
   def collect_texts(el, tx=0.0, ty=0.0, out=None):
       if out is None: out = []
       m = TR.search(el.get('transform', ''))
       if m: tx, ty = tx + float(m.group(1)), ty + float(m.group(2))
       if el.tag.endswith('}text'):
           x = tx + float(el.get('x', '0')); y = ty + float(el.get('y', '0'))
           s = ''.join(el.itertext()).strip()
           if s:
               w = sum(13 if ord(c) > 0x2e80 else 7.2 for c in s)  # CJK ~ fontSize px, latin ~0.55x
               a = el.get('text-anchor', 'start')
               x0 = x - w/2 if a == 'middle' else (x - w if a == 'end' else x)
               out.append((x0, y-11, x0+w, y+3, s[:24]))
       for c in el: collect_texts(c, tx, ty, out)
       return out
   # flag pairs with ox>5 and oy>5 intersection
   ```
   To fix overlaps, `#spacing` and `#padding` do not move edge labels because nomnoml places them mid-edge. Drop the label and move its meaning into the target node's `|` body, for example `예/아니오` becomes `조건 충족` and `조건 미충족`.
2. Sweep full PDFs via contact sheets, because spot-checking two pages does not satisfy a zero-defect requirement:
   ```bash
   pdftoppm -png -r 60 out.pdf /tmp/pgs/pg
   cd /tmp/pgs && montage $(ls pg-*.png | sort -V | sed -n '1,9p') -tile 3x3 -geometry +2+2 sheet1.png  # repeat per 9 pages
   ```
   Read each sheet with vision for blank pages, missing SVGs, and broken layout. Pair with one or two full-res pages for glyph detail, plus `pdffonts` (CJK `emb yes uni yes`), `pdfinfo` (A4, page count), and `pdftotext | grep` sentinels. If `inspect_image` fails, use the screenshot operation above.
3. For a one-command Korean md-to-PDF with TOC page numbers, follow the pipeline above plus these additions:
   - Resolve each `img src` against its own file's directory to an absolute `file://` path, or inline it, before concatenation. Relative SVG paths across directories are incompatible.
   - Render with `google-chrome --headless=new --disable-gpu --no-pdf-header-footer --virtual-time-budget=20000 --print-to-pdf=out.pdf file:///abs/in.html`, which honors CSS `@page` A4.
   - For TOC page numbers without CDP, give each doc section a `<div class="docpath">rel/path</div>` first element plus `break-before: page`. Extract the doc-to-page map where the first non-empty line equals the docpath. Inject it into `tabular-nums` spans, re-render, and loop until stable (at most two passes).
   - Do not inject footer page numbers via absolutely-positioned divs at computed mm offsets. The pixel math is fragile, so skip footers or use CDP `page.pdf` footer templates.

## Traps

- Renaming directories referenced by committed measurement JSONs: rerun the generators and assert only path strings plus `generated_at` changed, with the metrics byte-identical. Never `sed` historical UA strings, task identifiers, or provenance manifests.
- A blockquote caption (`> caption`) directly followed by prose swallows the next paragraph, so leave a blank line after it.
- A trigger like `렌더링해서 확인을 꼭 해` means the user wants rendered proof, not just a green build.

## Verify

- `pdfinfo report.pdf` prints the page count and `A4`, and `pdffonts report.pdf` shows the CJK font `emb yes` with `uni yes`.
- `pdftotext report.pdf - | grep <expected CJK string>` finds real text, and `pdftoppm -png -r 110 -f 1 -l 1 report.pdf pg` plus `inspect_image` on the PNG (or the screenshot operation) confirms glyph rendering.
- Every contact sheet was vision-read, and the overlap checker reported no pairs.

## Absorbed Procedures and Routing Table

The following specialized procedures are preserved byte-identically in `references/`. Read the indicated reference file when matching specific situations:

| Situation / Mode | absorbed Trigger | Reference Link |
|---|---|---|
| `skill://rendered-artifact-workflow/references/verify-mermaid-diagram-renders.md` | Use when verifying that a mermaid diagram in markdown parses via mermaid-cli and that classDef styling reaches nodes ... | [skill://rendered-artifact-workflow/references/verify-mermaid-diagram-renders.md](references/verify-mermaid-diagram-renders.md) |
| `skill://rendered-artifact-workflow/references/verify-text-fitting-renderer.md` | Use when a text-fitting renderer (`lengthAdjust`, canvas, PDF) emits unreadable text despite valid output and green t... | [skill://rendered-artifact-workflow/references/verify-text-fitting-renderer.md](references/verify-text-fitting-renderer.md) |

## Absorbed situations

- react-pptx-assignment (references/react-pptx-assignment.md): Use when implementing the weekly React PPTX assignment in the target app with verification.
- study-unit-and-slide-workflow (references/study-unit-and-slide-workflow.md): Use when grounding or adding Part 1 theme-study units (`NN_<slug>`) or authoring, building, and publishing Beamer and LuaLaTeX decks under `tools/slides/decks` in read-the-damn-code-study.

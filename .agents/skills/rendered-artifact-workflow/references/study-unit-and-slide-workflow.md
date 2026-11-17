---
name: study-unit-and-slide-workflow
description: 'Use when grounding or adding Part 1 theme-study units (`NN_<slug>`) or authoring, building, and publishing Beamer and LuaLaTeX decks under `tools/slides/decks` in read-the-damn-code-study.'
---

# Run the study unit and slide workflow

A unit is a source-backed analysis and a deck is an evidence card in `~/study/read-the-damn-code-study`. Sequence matters: units ground first, decks build last, and QA runs before any push.

## Procedure

1. Read the theme-study contract: the `AGENTS.md` Theme-study units section, then `part1-opensource-reading/_template/{THEME,PROFILE}.ko.md`.
2. Prepare and verify submodule pins before authoring, following `## Pin and citation rules`.
3. Author unit documents and profiles, then run the COMPOUND step across all units.
4. Create or revise decks last, after unit documents are committed, following `## Deck rules`.
5. Integrate review-bot commits before PR-branch edits. CodeRabbit Chat commits (author `coderabbitai[bot]`) land on the remote PR branch, so start from the newest remote state:
   ```sh
   git fetch origin <branch>
   git rev-list --left-right --count origin/<branch>...HEAD   # left=origin ahead, right=HEAD ahead
   git merge-base --is-ancestor HEAD origin/<branch> && echo ANCESTOR
   ```
   When origin is ahead and HEAD is an ancestor, back up changed files with `git stash push -- <changed files>` and integrate with `git merge --ff-only origin/<branch>`. Re-apply the fixes, then drop the stash with `git stash drop` only after the fixes are reapplied. Bot refactors such as a shared `prepareDeck` can move anchors, so re-read affected regions first.
6. Strip LuaLaTeX timestamp churn from generated PDFs, because `node tools/slides/build.mjs` embeds a timestamp in every committed `tools/slides/dist/<id>.pdf` and a rebuild can mark identical PDFs modified:
   ```sh
   for id in 01_boltdb 02_ripgrep 03_fzf 04_crossbeam 05_lua 06_coding-agents 07_agent-frameworks 08_inference-runtimes 09_tensor-frameworks 10_ml-frameworks part2-fundamentals; do
     git show HEAD:tools/slides/dist/$id.pdf > /tmp/h_$id.pdf 2>/dev/null || continue
     pdftotext /tmp/h_$id.pdf /tmp/h_$id.txt 2>/dev/null
     pdftotext tools/slides/dist/$id.pdf /tmp/w_$id.txt 2>/dev/null
     cmp -s /tmp/h_$id.txt /tmp/w_$id.txt && git checkout -- tools/slides/dist/$id.pdf && echo "$id restored" || echo "$id kept"
   done
   ```
   Commit a PDF only when its content changed, together with its `deck.tex`.
7. Run the build, probe, and campaign QA in `## QA gates`.
8. Audit and close out per `## Close-out`.

## Pin and citation rules

- Analyzed SHAs go in wave-1 profiles, not digest files, and each carries a full 40-character `Analyzed ref`.
- Verify every candidate SHA upstream with `git ls-remote` or a fetch before pinning. If unavailable, pin HEAD at add time and record that fallback in the document's `출처` section.
- Follow organization redirects when pinning, record both URLs, and cite the redirect target.
- Use `NN_<slug>/references/<repo-name>` for the checked-out source, one submodule home per repository.
- The digest URI and every wave-1 profile URI are handoff records, and `agent://`, `history://`, and `local://` are valid forms.
- Cite pinned repositories from local reads. For other sources fetch `raw.githubusercontent.com/<org>/<repo>/<sha>/<path>` or shallow-clone under `/tmp`, and never invent a line number.
- Every document, including profiles, ends with `## 출처`. Never use `/tree/` links. Claim-bearing blob links include `#L`, while bibliography-only links may omit it when anchored. Never put `/tmp/` paths in prose.
- Workers write files only. The parent stages, validates with `node tools/validate --staged`, and commits serially per unit.
- A designer-owned hero uses the house palette and ships committed SVG plus its DSL source.

## Deck rules

- State the audience delta: what experienced TypeScript, Java, Go, or C++ developers must learn beyond their home language.
- Give every frame one role: divider, claim, code evidence, mechanism walkthrough, comparison, or closing.
- Name the evidence source per claim: source line, pinned commit, committed SVG, stepper, or code slice.
- Push detail into speaker notes so a frame stays skimmable in three seconds.
- Use the Beamer equivalents: `\section{}`, one-sentence `\frametitle{}`, at most five `itemize` bullets, a one-line `Takeaway`, and `\note{}`. Keep headings plain text and move code that harms contrast into body evidence.
- Preserve source lines, pinned commits, source chips, URLs, and deeper-reading links, retaining verbatim excerpts exactly when required.
- Use the shared Beamer theme and title-slide adapter. Do not recreate title chrome or hand-draw a second theme, and keep imports, theme invocation, helper names, source chips, and links stable unless required.
- Read only the relevant `AGENTS.md`, `tools/slides/README.md`, shared Beamer and LuaLaTeX style plus macros, and the target deck sections.
- Rewrite prose-heavy frames as assertion title plus compact evidence and speaker notes, preserving Korean canonical text.
- Add or reuse a committed SVG or stepper for mechanisms spanning files or layers, and annotate the code evidence instead for a single-function mechanism.
- Use absolute GitHub URLs for document links after checking `git remote -v` for the real remote organization.
- Hand aesthetic and new-diagram decisions to a `designer` subagent. Diagrams ship source DSL and committed SVG and must be legible in the rendered deck, not just standalone.
- Prefer bullets, code, two-column evidence, existing steppers, and compact captions. Decorative frames that add no understanding are unacceptable.
- New diagrams use the house palette. D2 covers architecture or pipelines, nomnoml covers structure or relationships, bytefield covers layouts, and Vega-Lite is only for real cited numbers. Never Mermaid or ASCII diagrams.
- Give every SVG a self-contained light background and a caption in the frame.
- Do not paraphrase code slices when the brief demands verbatim evidence. In final review, diff required slices against their pinned source and watch for `...` elision, `/* Helper */`, or rewritten error strings.
- Do not hand-edit `dist/` PDFs, drop source metadata from title frames, or put Part 2 material in Part 1. Do not create charts without sourced numbers, accept unreadable SVGs, leave paragraph bodies on frames, or skip designer review.

## QA gates

- The slide build is the QA gate for `tools/` because the general validator does not cover it.

1. Syntax-check and build: `node --check tools/slides/build.mjs`, then `node tools/slides/build.mjs`, which must exit 0 and print `built N deck(s)`. A focused change passes the deck id.
2. Compile one deck at a time with the project's LuaLaTeX command, for example `latexmk -lualatex` on `tools/slides/decks/<id>/deck.tex`, to avoid parallel-worker races. Final PDFs go under `tools/slides/dist/`.
3. Render pages to PNG with the repository's PDF renderer, for example `pdftoppm -png`. Inspect title, divider, content, code-heavy, and diagram frames, rendering the densest for overflow QA.
4. Search Beamer frame headings for inline raw or backtick code and remove it when it harms readability.
5. From the repository root run `node tools/validate --all`, `node tools/validate --all --diagrams`, and `node tools/validate --staged`. Optional font warnings are non-fatal only after PNG visual QA passes.
6. Probe the watch loop: start `tools/slides/build.mjs --watch <deck>` through the project process manager and wait for `Watching for`. Move a referenced SVG away, and the build must report `error: ... missing or out-of-repo asset`, then `Caught a SIGTERM at ...latexmk`, and exit 1. Restore the SVG afterward.
7. Probe the static gate: place `_probe.tex` in the deck directory with commented `\pause`, `\tiny`, `\verb`, and `\begin{minted}` lines, and the build must exit 0. Delete the probe afterward.
8. Probe the uppercase SVG cache path: copy an asset to a `.SVG` path and point one `\assetcard` at it. The build must print `asset: ... -> ...pdf` plus an include like `[N<...pdf>]`, proving `\StrGobbleRight` resolves the extension. Restore the deck and delete the uppercase asset afterward.
9. Audit each unit with a fresh reviewer then one fixer. Missing `## 출처` in profiles means fix the template when template drift caused it, not just individual units.
10. In the unit audit, a citation's claim must match the cited line: content-match ten sampled permalinks, because an HTTP 200 alone is not proof.
11. Flag `/tree/` directory links, bare blob links, boxart `└──` fences, monospace-stack diagrams, and multi-claim bullets with no inline anchors.
12. Scope citation-hygiene scans to exclude `references/`, because vendored content is noisy.

## Close-out

- Before committing a PR-branch deck change, confirm the diff stays in the slide surface with no restricted disclosure:

```sh
git diff --name-only origin/<branch>..HEAD | grep -vE '^tools/slides/'   # expect nothing outside
git diff origin/<branch>..HEAD | grep -inE 'visibility:[[:space:]]*local-only|track:[[:space:]]*internal|internal-only|claude-code|secret|api[_-]?key'  # expect none
```

- Commit in file groups of at most two or three files with a `fix(slides):` subject and no agent trailers.
- Push fast-forward only with `git push -u origin HEAD`, never force, and confirm `git rev-parse HEAD` equals `git ls-remote origin refs/heads/<branch> | cut -f1`.
- Run the unit campaign from detached HEAD and publish its tip with `git branch -f main <tip> && git push origin main`, never forced. If `main` is checked out mid-campaign, recover with `git reflog` and detach at the tip. Uncommitted edits to files identical across both refs survive the checkout.
- Run `node tools/validate --all` and `node tools/validate --all --diagrams` to exit 0, run `git submodule update --init`, and confirm status shows no `+` or `-` drift.
- Verify COMPOUND row counts against `git ls-files <unit>/decisions` and `git ls-files <unit>/breakdowns`.
- Have one final whole-campaign `task_deep` reviewer inspect cross-cutting risks: NOTES closure, shared-system SHA consistency, deck-source honesty, and scope diff.
- Keep final PDFs, required SVG and DSL sources, unit documents, and citations in the same published change. Re-run the timestamp comparison before the final push so generated noise does not obscure the real diff.

## Verify

- `node tools/slides/build.mjs` exits 0 printing `built N deck(s)`, and `node tools/validate --all --diagrams` exits 0.
- Every committed PDF's extracted text matches the prior artifact unless the content really changed, and `git submodule status` shows no drift.

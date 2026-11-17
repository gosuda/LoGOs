---
name: verify-mermaid-diagram-renders
description: 'Use when verifying that a mermaid diagram in markdown parses via mermaid-cli and that classDef styling reaches nodes in the SVG, after editing `class` or `classDef` lines or before claiming a render works. Not for authoring a new diagram. Use visual-diagram.'
---

# Prove a mermaid diagram renders with styling

A malformed `class` line, a node id typo, or an unclosed subgraph breaks the whole diagram on GitHub while the source still looks fine. Reading the block is not evidence, and a successful render proves parsing but not that `classDef` styling reached the nodes.

## Procedure

1. Extract every fenced ` ```mermaid ` block to its own `.mmd` file:
   ```python
   import re, pathlib
   for f in ['docs/architecture.md','README.md']:
       for i,b in enumerate(re.findall(r'```mermaid\n(.*?)```', pathlib.Path(f).read_text(), re.S)):
           pathlib.Path(f"/tmp/mmd_{pathlib.Path(f).stem}_{i}.mmd").write_text(b)
   ```
2. Run the static pre-check before rendering, because it is cheap and catches most breakage. Confirm every id referenced in a `class` statement is actually defined:
   ```python
   defined = set(re.findall(r'(?:^|[\s\[\|>-])([A-Za-z_][A-Za-z0-9_]*)\s*\[', blk))
   defined |= set(re.findall(r'subgraph\s+([A-Za-z_][A-Za-z0-9_]*)', blk))
   referenced = set()
   for line in blk.splitlines():
       m = re.match(r'\s*class\s+([A-Za-z0-9_,]+)\s+\w+\s*$', line)
       if m: referenced |= set(m.group(1).split(','))
   print("undefined:", sorted(referenced - defined) or "none")
   ```
   Undefined ids are silently ignored, so the node renders unstyled. That is exactly the bug class where a subgraph added later never joins the existing `class` line.
3. Render with mermaid-cli plus a puppeteer config, capturing the real exit code:
   ```bash
   cd /tmp && printf '{"args":["--no-sandbox","--disable-setuid-sandbox"]}' > pptr.json
   npx --yes @mermaid-js/mermaid-cli@11 -i diagram.mmd -o out.svg -p pptr.json > mmdc.log 2>&1
   echo "REAL_EXIT=$?"
   ```
   `npx --yes @mermaid-js/mermaid-cli@11` works without a local install, about 25 seconds on the first run. On most Linux hosts Chromium fails with `No usable sandbox!` because AppArmor restricts unprivileged user namespaces, and `-p /dev/null` itself errors, so use the config file.
4. Confirm the styling reached the nodes, allowing the mermaid v11 id prefix:
   ```python
   import re, pathlib
   svg = pathlib.Path('/tmp/out.svg').read_text()
   nodes = re.findall(r'<g class="([^"]*)"[^>]*id="[\w-]*?flowchart-([A-Za-z0-9_]+)-\d+"', svg)
   assert nodes, "regex matched nothing - fix the pattern before drawing conclusions"
   styled = {nid for cls,nid in nodes if 'offline' in cls.split()}   # your classDef name
   print("total nodes:", len(nodes), "| styled:", sorted(styled))
   ```
   Mermaid v11 emits `id="my-svg-flowchart-<NodeId>-<N>"` rather than `id="flowchart-<NodeId>-<N>"`. A regex anchored on `flowchart-` therefore returns zero matches, which reads like broken styling when the check itself is the bug. Mermaid emits `class="node default <yourClass>"`. Diff `styled` against the set named in the `class A,B,C yourClass` statement, reporting missing and unexpected separately.

## Traps

- `cmd | tail` reports tail's exit code: `` `npx ... 2>&1 | tail -5; echo "exit=$?"` `` prints `tail`'s status, reliably `0` even when mmdc died. Redirect to a log, capture `$?` on the unpiped command, and read the log.
- Trusting render success as styling proof: a successful render proves parsing only, so always run the node-class check of step 4.

## Verify

Claim exactly what the render proved, in the form `renders under mermaid-cli 11.x with all N nodes carrying the expected class`. GitHub pins its own mermaid version, so unless the render used that version, do not claim GitHub output was observed. Long-standing `classDef` and `class` syntax rarely diverges, but that is an inference, not a check.

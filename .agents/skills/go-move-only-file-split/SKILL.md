---
name: go-move-only-file-split
description: "Use when Go files must be split to meet a file-length cap, or when a refactor claims to only move declarations: scripted split plus a declaration-hash proof that no declaration changed."
---

# Move-only split of Go files

## When
A file passes a length cap (the project's own lint, a review rule) and must be split with no change in behaviour. Do it with a script. A worker that retypes a 1,000-line file is slow and can change tokens; in one run seven such workers produced nothing in 23 minutes and the script finished in about a minute.

## Steps
1. List the top-level declarations of the file with exact line ranges. Parse with `go/parser` and `parser.ParseComments`; a declaration starts at `Doc.Pos()` when it has a doc comment and ends at `End()`.
2. Choose contiguous ranges by first and last declaration name, one part of the code per new file. Name the file for what it holds, in the naming style of the package. A type stays above its methods in the file that holds it (gocritic `typeDefFirst`).
3. Write the new file: the `package` line, a copy of the old file's whole import block, then the moved lines unchanged. Remove those lines from the old file and collapse double blank lines.
4. Prune imports by compiling. Run `go build ./<pkg>/`, read each `file:line:col: "path" imported and not used` (also `imported as X and not used`), delete those lines, and repeat until the build passes. Import paths stay exact, and no `goimports` binary is needed.
5. Run the repository's formatter on the old and new files.

## Proof that it is move-only
At the commit you split from, print every top-level declaration that is not an import, for every non-test file of the package, with `go/printer`, and hash it. Keep the sorted list of `name:hash`. Do the same on the working tree after the split. The two lists must be equal.

```go
for _, d := range f.Decls {
	if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.IMPORT {
		continue
	}
	var b bytes.Buffer
	_ = printer.Fprint(&b, fset, d)
	sum := sha256.Sum256(b.Bytes())
	hashes = append(hashes, name(d)+":"+hex.EncodeToString(sum[:8]))
}
sort.Strings(hashes)
```

Take the baseline at the exact base commit. A baseline from an earlier commit shows unrelated edits as differences.

## Gates and commit
`go build ./...`, the package tests with `-race`, the linter, and the project's own lint for the split packages. One commit for all files of the split; the body states that every declaration prints the same before and after.

## Pitfalls
- Land behaviour-changing edits, such as linter auto-fixes, in their own commit before the split.
- Do not split a package while another worker edits it.
- Leave headroom under the cap, and report files that are near it but were not part of the split.

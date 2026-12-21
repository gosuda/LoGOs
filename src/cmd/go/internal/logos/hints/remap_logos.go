// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"bytes"
	"go/scanner"
	"go/token"
	"path/filepath"
	"strings"
)

func remapBoundary(src []byte, name string, boundary int) int {
	file := token.NewFileSet().AddFile(filepath.Clean(name), -1, len(src))
	var sc scanner.Scanner
	sc.Init(file, src, nil, 0)
	for {
		pos, tok, _ := sc.Scan()
		if tok == token.EOF {
			return boundary
		}
		phys := file.PositionFor(pos, false)
		adj := file.PositionFor(pos, true)
		if phys == adj {
			continue
		}
		boundary = min(boundary, phys.Line)
		if adj.Line < boundary && mayNameSameFile(phys.Filename, adj.Filename) {
			boundary = adj.Line
		}
	}
}

func mayNameSameFile(physical, adjusted string) bool {
	if adjusted == "" || adjusted == physical {
		return true
	}
	if filepath.IsAbs(physical) == filepath.IsAbs(adjusted) {
		return false
	}
	absolute, relative := physical, adjusted
	if filepath.IsAbs(relative) {
		absolute, relative = relative, absolute
	}
	const sep = string(filepath.Separator)
	const parent = ".." + sep
	for strings.HasPrefix(relative, parent) {
		relative = relative[len(parent):]
	}
	return strings.HasSuffix(absolute, sep+relative)
}

func maskInterpolationText(src []byte) []byte {
	if !bytes.Contains(src, []byte(`$"`)) {
		return src
	}
	masked := bytes.Clone(src)
	var expressionBraceDepths []int
	for base := 0; base < len(src); {
		file := token.NewFileSet().AddFile("", -1, len(src)-base)
		var sc scanner.Scanner
		sc.Init(file, src[base:], nil, 0)
	code:
		for {
			pos, tok, _ := sc.Scan()
			i := base + file.Offset(pos)
			switch tok {
			case token.EOF:
				return masked
			case token.ILLEGAL:
				if bytes.HasPrefix(src[i:], []byte(`$"`)) {
					masked[i], masked[i+1] = '_', ' '
					base = i + 2
					break code
				}
			case token.LBRACE:
				if len(expressionBraceDepths) != 0 {
					expressionBraceDepths[len(expressionBraceDepths)-1]++
				}
			case token.RBRACE:
				if n := len(expressionBraceDepths); n != 0 {
					if expressionBraceDepths[n-1] == 0 {
						expressionBraceDepths = expressionBraceDepths[:n-1]
						base = i + 1
						break code
					}
					expressionBraceDepths[n-1]--
				}
			}
		}
		for base < len(src) {
			c := src[base]
			base++
			if c == '\n' {
				break
			}
			if c == '{' && (base == len(src) || src[base] != '{') {
				expressionBraceDepths = append(expressionBraceDepths, 0)
				break
			}
			masked[base-1] = ' '
			if c == '"' {
				break
			}
			if (c == '\\' || c == '{') && base < len(src) && src[base] != '\n' {
				masked[base] = ' '
				base++
			}
		}
	}
	return masked
}

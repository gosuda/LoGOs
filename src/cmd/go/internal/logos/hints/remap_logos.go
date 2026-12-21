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

type directiveMap struct {
	file        *token.File
	boundary    int
	complete    int
	foreignLine int
}

// nesting is one open delimiter of the scanned source. In an expr level
// no semicolon completes a statement. decl records that the current
// top-level statement declares a function, whose signature may name func
// types; otherwise literal records that the statement opened a func
// literal, whose brace continues it.
type nesting struct {
	expr    bool
	decl    bool
	literal bool
}

func scanDirectives(src []byte, name string, limit int) directiveMap {
	file := token.NewFileSet().AddFile(filepath.Clean(name), -1, len(src))
	m := directiveMap{file: file, boundary: limit, foreignLine: limit}
	var sc scanner.Scanner
	sc.Init(file, src, nil, 0)
	nest := []nesting{{}}
	prev := token.SEMICOLON
	for {
		pos, tok, _ := sc.Scan()
		if tok == token.EOF {
			return m
		}
		top := nest[len(nest)-1]
		switch tok {
		case token.FUNC:
			f := &nest[len(nest)-1]
			f.decl = f.decl || len(nest) == 1 && prev == token.SEMICOLON
			f.literal = f.literal || !f.decl
		case token.LPAREN, token.LBRACK:
			group := tok == token.LPAREN && (prev == token.IMPORT || prev == token.CONST || prev == token.VAR || prev == token.TYPE)
			nest = append(nest, nesting{expr: top.expr || !group})
		case token.LBRACE:
			nest = append(nest, nesting{expr: top.expr || top.literal || prev == token.STRUCT || prev == token.INTERFACE})
		case token.RPAREN, token.RBRACK, token.RBRACE:
			if len(nest) > 1 {
				nest = nest[:len(nest)-1]
			}
		case token.SEMICOLON:
			nest[len(nest)-1] = nesting{expr: top.expr}
		}
		prev = tok
		phys := file.PositionFor(pos, false)
		adj := file.PositionFor(pos, true)
		if phys == adj {
			// A semicolon inside an expression, such as one ending a
			// statement of a function literal argument, leaves the
			// enclosing statement open.
			if tok == token.SEMICOLON && !top.expr && phys.Line < m.boundary {
				m.complete = phys.Offset
			}
			continue
		}
		m.boundary = min(m.boundary, phys.Line)
		if mayNameSameFile(phys.Filename, adj.Filename) {
			m.boundary = min(m.boundary, adj.Line)
		} else {
			m.foreignLine = min(m.foreignLine, adj.Line)
		}
	}
}

func (m directiveMap) physical(x lineIndex, s Span) bool {
	if s.StartLine >= m.boundary || s.EndLine >= m.boundary {
		return false
	}
	start := x.starts[s.StartLine-1] + s.StartCol - 1
	end := x.starts[s.EndLine-1] + s.EndCol - 1
	if end < start {
		return false
	}
	// Only the start filename survives in a diagnostic. A completed
	// statement cannot continue into a later foreign mapping.
	if s.EndLine >= m.foreignLine && end > m.complete {
		return false
	}
	for _, off := range [...]int{start, end} {
		pos := m.file.Pos(off)
		if m.file.PositionFor(pos, true) != m.file.PositionFor(pos, false) {
			return false
		}
	}
	return true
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
	var outer int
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
					if len(expressionBraceDepths) == 0 {
						outer = i
					}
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
			if c == '"' {
				if len(expressionBraceDepths) == 0 {
					// Keep the entire literal a single token, including any
					// directives scoped to interpolation subparsers.
					masked[outer], masked[base-1] = '`', '`'
					for j := outer + 1; j < base-1; j++ {
						if src[j] != '\n' {
							masked[j] = ' '
						}
					}
				}
				break
			}
			if (c == '\\' || c == '{') && base < len(src) && src[base] != '\n' {
				base++
			}
		}
	}
	return masked
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"bytes"
	"go/scanner"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
)

type directiveMap struct {
	file        *token.File
	boundary    int
	complete    int
	foreignLine int
	remapped    []lineRemap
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

// lineRemap is a logical line range [lo, hi] onto which a line directive
// inside an interpolation expression may move compiler positions. The
// directive is scoped to its expression's subparser, so it neither moves
// positions outside that expression nor appears to scanDirectives.
type lineRemap struct {
	file   string
	lo, hi int
}

// fragment is one open interpolation expression. Its directives start
// counting lines at offset from.
type fragment struct {
	braces     int
	file       string
	directives []fragmentDirective
}

type fragmentDirective struct {
	file       string
	line, from int
}

func scanDirectives(src []byte, name string, limit int, remaps []lineRemap) directiveMap {
	file := token.NewFileSet().AddFile(filepath.Clean(name), -1, len(src))
	m := directiveMap{file: file, boundary: limit, foreignLine: limit}
	for _, r := range remaps {
		adj := r.file
		if adj != "" && !filepath.IsAbs(adj) {
			adj = filepath.Join(filepath.Dir(file.Name()), adj)
		}
		if mayNameSameFile(file.Name(), adj) {
			m.remapped = append(m.remapped, r)
		}
	}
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
	for _, r := range m.remapped {
		if s.StartLine <= r.hi && r.lo <= s.EndLine {
			return false
		}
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

// maskInterpolationText hides interpolated string literals from
// scanDirectives and reports the logical lines that line directives
// inside their expressions may claim.
func maskInterpolationText(src []byte) ([]byte, []lineRemap) {
	if !bytes.Contains(src, []byte(`$"`)) {
		return src, nil
	}
	masked := bytes.Clone(src)
	var frags []fragment
	var remaps []lineRemap
	var outer int
	for base := 0; base < len(src); {
		file := token.NewFileSet().AddFile("", -1, len(src)-base)
		var sc scanner.Scanner
		sc.Init(file, src[base:], nil, scanner.ScanComments)
	code:
		for {
			pos, tok, lit := sc.Scan()
			i := base + file.Offset(pos)
			n := len(frags)
			switch tok {
			case token.EOF:
				return masked, remaps
			case token.ILLEGAL:
				if bytes.HasPrefix(src[i:], []byte(`$"`)) {
					if n == 0 {
						outer = i
					}
					base = i + 2
					break code
				}
			case token.COMMENT:
				if n != 0 {
					frags[n-1].directive(src, i, lit)
				}
			case token.LBRACE:
				if n != 0 {
					frags[n-1].braces++
				}
			case token.RBRACE:
				if n != 0 {
					if frags[n-1].braces == 0 {
						for _, d := range frags[n-1].directives {
							remaps = append(remaps, lineRemap{d.file, d.line, d.line + bytes.Count(src[d.from:i], []byte("\n"))})
						}
						frags = frags[:n-1]
						base = i + 1
						break code
					}
					frags[n-1].braces--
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
				frags = append(frags, fragment{})
				break
			}
			if c == '"' {
				if len(frags) == 0 {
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
	return masked, remaps
}

// directive records comment, found at offset at, if the compiler's
// interpolation subparser honors it as a line directive.
func (f *fragment) directive(src []byte, at int, comment string) {
	from := at
	text := comment[2:]
	if comment[1] == '*' {
		text = strings.TrimSuffix(text, "*/")
	} else {
		nl := bytes.IndexByte(src[at:], '\n')
		if at != 0 && src[at-1] != '\n' || nl < 0 {
			return
		}
		from = at + nl + 1
	}
	text, ok := strings.CutPrefix(text, "line ")
	if !ok {
		return
	}
	name, line, col, ok := lineDirective(text)
	if !ok {
		return
	}
	if name == "" && col {
		name = f.file
	} else if name != "" {
		name = filepath.Clean(name)
	}
	f.file = name
	f.directives = append(f.directives, fragmentDirective{name, line, from})
}

// lineDirective parses text following "line " as cmd/compile/internal/syntax
// does, reporting whether it names a column and is a valid directive.
func lineDirective(text string) (name string, line int, col, ok bool) {
	const posMax = 1 << 30
	name, last, _ := strings.CutLast(text, ":")
	n, err := strconv.ParseUint(last, 10, 0)
	if err != nil {
		return "", 0, false, false
	}
	if file, first, found := strings.CutLast(name, ":"); found {
		if l, err := strconv.ParseUint(first, 10, 0); err == nil {
			if n-1 >= posMax {
				return "", 0, false, false
			}
			name, n, col = file, l, true
		}
	}
	return name, int(n), col, n-1 < posMax
}

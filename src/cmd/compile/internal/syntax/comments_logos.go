// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package syntax

import (
	"bytes"
	"io"
	"strings"
)

func CommentsDoMode(src io.Reader, mode Mode, handler func(line, col uint, text string)) {
	var s scanner
	s.init(src, handler, comments|uint(mode))
	for s.tok != _EOF {
		s.next()
	}
}

func ParenEnd(src []byte, open Pos, mode Mode) (Pos, bool) {
	return closeEnd(src, open, mode, _Lparen, _Rparen)
}

func BracketEnd(src []byte, open Pos, mode Mode) (Pos, bool) {
	return closeEnd(src, open, mode, _Lbrack, _Rbrack)
}

func closeEnd(src []byte, open Pos, mode Mode, openTok, closeTok token) (Pos, bool) {
	if pos, ok := closeEndFrom(src, open, mode, openTok, closeTok, open.Line()); ok {
		return pos, true
	}
	return closeEndFrom(src, open, mode, openTok, closeTok, linebase)
}

func closeEndFrom(src []byte, open Pos, mode Mode, openTok, closeTok token, startLine uint) (Pos, bool) {
	from, ok := lineOffset(src, startLine)
	if !ok {
		return Pos{}, false
	}
	var s scanner
	s.init(bytes.NewReader(src[from:]), func(uint, uint, string) {}, uint(mode))
	depth := 0
	for s.next(); s.tok != _EOF; s.next() {
		line := startLine + s.line - linebase
		if depth == 0 && s.tok == _Literal && s.kind == InterpLit &&
			interpSpanContains(s.lit, line, s.col, open) {
			if s.bad {
				return Pos{}, false
			}
			litPos := MakePos(open.Base(), line, s.col)
			return interpCloseEnd(s.lit, litPos, open, mode, openTok, closeTok)
		}
		if depth == 0 {
			if s.tok == openTok && line == open.Line() && s.col == open.Col() {
				depth = 1
			}
			continue
		}
		switch s.tok {
		case openTok:
			depth++
		case closeTok:
			depth--
		}
		if depth == 0 {
			return MakePos(open.Base(), line, s.col+1), true
		}
	}
	return Pos{}, false
}

func interpSpanContains(lit string, startLine, startCol uint, open Pos) bool {
	line, col := startLine, startCol
	for i := range len(lit) {
		if lit[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	atOrAfter := open.Line() > startLine || open.Line() == startLine && open.Col() >= startCol
	beforeEnd := open.Line() < line || open.Line() == line && open.Col() < col
	return atOrAfter && beforeEnd
}

func interpCloseEnd(lit string, litPos Pos, open Pos, mode Mode, openTok, closeTok token) (Pos, bool) {
	var p parser
	p.file = open.Base()
	p.errh = func(error) {}
	p.mode = mode
	inner := strings.TrimSuffix(strings.TrimPrefix(lit, `$"`), `"`)
	_, frags := p.splitInterp(inner, litPos)
	for _, frag := range frags {
		if frag.bad {
			continue
		}
		if !spanContainsPos(open, frag.line, frag.col, frag.closeLine, frag.closeCol) {
			continue
		}
		return fragCloseEnd(frag, open, mode, openTok, closeTok)
	}
	return Pos{}, false
}

func spanContainsPos(pos Pos, startLine, startCol, endLine, endCol uint) bool {
	atOrAfter := pos.Line() > startLine || pos.Line() == startLine && pos.Col() >= startCol
	beforeEnd := pos.Line() < endLine || pos.Line() == endLine && pos.Col() < endCol
	return atOrAfter && beforeEnd
}

func fragCloseEnd(frag interpFrag, open Pos, mode Mode, openTok, closeTok token) (Pos, bool) {
	var s scanner
	s.init(strings.NewReader(frag.text), func(uint, uint, string) {}, uint(mode))
	s.source.setStart(frag.line, frag.col)
	depth := 0
	for s.next(); s.tok != _EOF; s.next() {
		if depth == 0 && s.tok == _Literal && s.kind == InterpLit &&
			interpSpanContains(s.lit, s.line, s.col, open) {
			if s.bad {
				return Pos{}, false
			}
			litPos := MakePos(open.Base(), s.line, s.col)
			return interpCloseEnd(s.lit, litPos, open, mode, openTok, closeTok)
		}
		if depth == 0 {
			if s.tok == openTok && s.line == open.Line() && s.col == open.Col() {
				depth = 1
			}
			continue
		}
		switch s.tok {
		case openTok:
			depth++
		case closeTok:
			depth--
		}
		if depth == 0 {
			return MakePos(open.Base(), s.line, s.col+1), true
		}
	}
	return Pos{}, false
}

func lineOffset(src []byte, line uint) (int, bool) {
	off := 0
	for l := uint(linebase); l < line; l++ {
		i := bytes.IndexByte(src[off:], '\n')
		if i < 0 {
			return 0, false
		}
		off += i + 1
	}
	return off, true
}

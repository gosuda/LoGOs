// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"slices"
	"sort"
	"unicode/utf8"

	"cmd/internal/logos/editmap"
)

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

type text struct {
	data        []byte
	starts      []int
	tokenStarts []int
}

func newText(data []byte) *text {
	return &text{data: data, starts: lineStarts(data), tokenStarts: editmap.LineStarts(data)}
}

func lineStarts(data []byte) []int {
	starts := []int{0}
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '\n':
			starts = append(starts, i+1)
		case '\r':
			if i+1 < len(data) && data[i+1] == '\n' {
				starts = append(starts, i+2)
				i++
			} else {
				starts = append(starts, i+1)
			}
		}
	}
	return starts
}

func (t *text) lineEnd(line int) int {
	return t.lineEndIn(t.starts, line)
}

func (t *text) lineEndIn(starts []int, line int) int {
	end := len(t.data)
	if line+1 < len(starts) {
		end = starts[line+1] - 1
	}
	if end > starts[line] && t.data[end-1] == '\r' {
		end--
	}
	return end
}

func (t *text) offset(p Position) int {
	off, _ := t.checkedOffset(p)
	return off
}

func (t *text) checkedOffset(p Position) (int, bool) {
	if p.Line < 0 {
		return 0, false
	}
	if p.Line >= len(t.starts) {
		return len(t.data), false
	}
	off, end := t.starts[p.Line], t.lineEnd(p.Line)
	units := 0
	for off < end && units < p.Character {
		r, size := utf8.DecodeRune(t.data[off:end])
		units += utf16Len(r)
		off += size
	}
	return off, units == p.Character
}

func (t *text) position(off int) Position {
	off = min(max(off, 0), len(t.data))
	line := sort.SearchInts(t.starts, off+1) - 1
	return Position{Line: line, Character: utf16Units(t.data[t.starts[line]:off])}
}

func (t *text) lineCol(line, col int) (int, bool) {
	if line < 1 || line > len(t.tokenStarts) || col < 1 {
		return 0, false
	}
	off := t.tokenStarts[line-1] + col - 1
	if off > t.lineEndIn(t.tokenStarts, line-1) {
		return 0, false
	}
	return off, true
}

func (t *text) replace(start, end int, repl string) *text {
	data := make([]byte, 0, len(t.data)-(end-start)+len(repl))
	data = append(data, t.data[:start]...)
	data = append(data, repl...)
	data = append(data, t.data[end:]...)
	return newText(data)
}

type piece struct {
	orig     bool
	text     string
	lo, hi   int
	ends     []int
	endsOK   bool
	breaks   int
	breaksOK bool
}

type batch struct {
	orig       []byte
	origStarts []int
	pieces     []piece
	total      int
	has        bool
}

func newBatch(t *text) *batch {
	b := &batch{}
	if t == nil {
		return b
	}
	b.orig = t.data
	b.origStarts = t.starts
	b.has = true
	b.total = len(t.data)
	if len(t.data) > 0 {
		b.pieces = []piece{{orig: true, hi: len(t.data)}}
	}
	return b
}

func (b *batch) pieceByte(p *piece, i int) byte {
	if p.orig {
		return b.orig[p.lo+i]
	}
	return p.text[p.lo+i]
}

func (b *batch) breakEnds(p *piece) []int {
	if p.orig {
		return b.origStarts
	}
	return p.ends
}

func (b *batch) underlyingLen(p *piece) int {
	if p.orig {
		return len(b.orig)
	}
	return len(p.text)
}

func (b *batch) underlyingByte(p *piece, i int) byte {
	if p.orig {
		return b.orig[i]
	}
	return p.text[i]
}

func (b *batch) ensureEnds(p *piece) {
	if p.orig || p.endsOK {
		return
	}
	ends := []int{}
	s := p.text
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\n':
			ends = append(ends, i+1)
		case '\r':
			if i+1 < len(s) && s[i+1] == '\n' {
				ends = append(ends, i+2)
				i++
			} else {
				ends = append(ends, i+1)
			}
		}
	}
	p.ends = ends
	p.endsOK = true
}

func (b *batch) breakSpan(p *piece) (int, int, bool) {
	b.ensureEnds(p)
	ends := b.breakEnds(p)
	lo := sort.SearchInts(ends, p.lo+1)
	hi := sort.SearchInts(ends, p.hi+1)
	trailing := p.hi > p.lo && p.hi < b.underlyingLen(p) && b.underlyingByte(p, p.hi-1) == '\r' && b.underlyingByte(p, p.hi) == '\n'
	return lo, hi, trailing
}

func (b *batch) pieceBreaks(p *piece) int {
	if p.breaksOK {
		return p.breaks
	}
	lo, hi, trailing := b.breakSpan(p)
	p.breaks = hi - lo
	if trailing {
		p.breaks++
	}
	p.breaksOK = true
	return p.breaks
}

func (b *batch) pieceBreakEnd(p *piece, j int) int {
	lo, hi, _ := b.breakSpan(p)
	if j < hi-lo {
		return b.breakEnds(p)[lo+j] - p.lo
	}
	return p.hi - p.lo
}

func (b *batch) startsLF(p *piece) bool {
	return p.hi > p.lo && b.pieceByte(p, 0) == '\n'
}

func (b *batch) endsCR(p *piece) bool {
	return p.hi > p.lo && b.pieceByte(p, p.hi-p.lo-1) == '\r'
}

func (b *batch) lineStart(line int) (int, bool) {
	if line == 0 {
		return 0, true
	}
	breaks := 0
	off := 0
	for i := range b.pieces {
		p := &b.pieces[i]
		eff := b.pieceBreaks(p)
		skip := false
		if i > 0 && b.endsCR(&b.pieces[i-1]) && b.startsLF(p) {
			eff--
			skip = true
		}
		if line > breaks && line <= breaks+eff {
			j := line - breaks - 1
			if skip {
				j++
			}
			end := b.pieceBreakEnd(p, j)
			if end == p.hi-p.lo && i+1 < len(b.pieces) && b.endsCR(p) && b.startsLF(&b.pieces[i+1]) {
				end++
			}
			return off + end, true
		}
		breaks += eff
		off += p.hi - p.lo
	}
	return b.total, false
}

func (b *batch) byteAt(off int) byte {
	for i := range b.pieces {
		p := &b.pieces[i]
		if n := p.hi - p.lo; off < n {
			return b.pieceByte(p, off)
		} else {
			off -= n
		}
	}
	return 0
}

func (b *batch) breakLenBefore(off int) int {
	if off >= 2 && b.byteAt(off-2) == '\r' && b.byteAt(off-1) == '\n' {
		return 2
	}
	return 1
}

func (b *batch) sliceBytes(start, end int) []byte {
	out := make([]byte, 0, max(end-start, 0))
	off := 0
	for i := range b.pieces {
		p := &b.pieces[i]
		pieceStart, pieceEnd := off, off+p.hi-p.lo
		if pieceEnd > start && pieceStart < end {
			lo := max(start, pieceStart) - pieceStart
			hi := min(end, pieceEnd) - pieceStart
			if p.orig {
				out = append(out, b.orig[p.lo+lo:p.lo+hi]...)
			} else {
				out = append(out, p.text[p.lo+lo:p.lo+hi]...)
			}
		}
		off = pieceEnd
		if off >= end {
			break
		}
	}
	return out
}

func (b *batch) checkedOffset(pos Position) (int, bool) {
	if pos.Line < 0 {
		return 0, false
	}
	start, ok := b.lineStart(pos.Line)
	if !ok {
		return b.total, false
	}
	end := b.total
	if next, has := b.lineStart(pos.Line + 1); has {
		end = next - b.breakLenBefore(next)
	}
	data := b.sliceBytes(start, end)
	units := 0
	i := 0
	for i < len(data) && units < pos.Character {
		r, size := utf8.DecodeRune(data[i:])
		units += utf16Len(r)
		i += size
	}
	return start + i, units == pos.Character
}

func (b *batch) setFull(s string) {
	b.pieces = nil
	if len(s) > 0 {
		b.pieces = []piece{{text: s, hi: len(s)}}
	}
	b.total = len(s)
	b.has = true
}

func (b *batch) splitAt(off int) int {
	if off <= 0 {
		return 0
	}
	if off >= b.total {
		return len(b.pieces)
	}
	acc := 0
	for i := range b.pieces {
		p := b.pieces[i]
		n := p.hi - p.lo
		if off == acc {
			return i
		}
		if off < acc+n {
			cut := off - acc
			left := p
			left.hi = p.lo + cut
			left.breaks, left.breaksOK = 0, false
			right := p
			right.lo = p.lo + cut
			right.breaks, right.breaksOK = 0, false
			b.pieces[i] = left
			b.pieces = slices.Insert(b.pieces, i+1, right)
			return i + 1
		}
		acc += n
	}
	return len(b.pieces)
}

func (b *batch) replaceRange(start, end int, repl string) {
	i := b.splitAt(start)
	j := b.splitAt(end)
	b.pieces = slices.Delete(b.pieces, i, j)
	if len(repl) > 0 {
		b.pieces = slices.Insert(b.pieces, i, piece{text: repl, hi: len(repl)})
	}
	b.total += len(repl) - (end - start)
}

func (b *batch) materialize() []byte {
	data := make([]byte, 0, b.total)
	for i := range b.pieces {
		p := &b.pieces[i]
		if p.orig {
			data = append(data, b.orig[p.lo:p.hi]...)
		} else {
			data = append(data, p.text[p.lo:p.hi]...)
		}
	}
	return data
}

func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

func utf16Units(b []byte) int {
	n := 0
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		n += utf16Len(r)
		b = b[size:]
	}
	return n
}

type posMap struct {
	*editmap.Map
	orig, low *text
}

func newPosMap(src, out []byte, m editmap.EditMap) (*posMap, error) {
	em, err := editmap.New(src, out, m)
	if err != nil {
		return nil, err
	}
	return &posMap{Map: em, orig: newText(src), low: newText(out)}, nil
}

func (m *posMap) toLowered(p Position) Position {
	o := m.orig.offset(p)
	if v, ok := m.LoweredOffset(o, editmap.Leading); ok {
		return m.low.position(v)
	}
	return m.low.position(m.LoweredOffsetNear(o, editmap.Leading))
}

func (m *posMap) toOriginal(p Position) Position {
	o, _ := m.OriginalOffset(m.low.offset(p), editmap.Leading)
	return m.orig.position(o)
}

func (m *posMap) rangeToLowered(r Range) Range {
	start := m.LoweredOffsetNear(m.orig.offset(r.Start), editmap.Leading)
	end := max(start, m.LoweredOffsetNear(m.orig.offset(r.End), editmap.Trailing))
	return Range{Start: m.low.position(start), End: m.low.position(end)}
}

func (m *posMap) rangeToOriginal(r Range) Range {
	loStart := m.low.offset(r.Start)
	loEnd := m.low.offset(r.End)
	if loEnd < loStart {
		loEnd = loStart
	}
	start, _ := m.OriginalOffset(loStart, editmap.Leading)
	end, _ := m.OriginalOffset(loEnd, editmap.Trailing)
	if loStart < loEnd {
		start, end = m.WidenOverGenerated(loStart, loEnd, start, end)
	}
	end = max(start, end)
	return Range{Start: m.orig.position(start), End: m.orig.position(end)}
}

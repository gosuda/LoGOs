// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"cmp"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeAtomicFixture(t *testing.T, name, src string) fixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
		t.Fatal(err)
	}
	return fixture{path: path, src: []byte(src)}
}

func byAtomicRule(t *testing.T, diags []Diagnostic, rule string) []Diagnostic {
	t.Helper()
	var out []Diagnostic
	for _, d := range diags {
		if d.RuleID == rule {
			out = append(out, d)
		}
	}
	if len(out) != 1 {
		t.Fatalf("diagnostics with rule %q: %+v", rule, diags)
	}
	return out
}

func applyTextEdits(t *testing.T, src []byte, edits []TextEdit) string {
	t.Helper()
	idx := newLineIndex(src)
	type byteEdit struct {
		start, end int
		text       string
	}
	raw := make([]byteEdit, 0, len(edits))
	for _, e := range edits {
		start, ok1 := positionByteOffset(src, idx, e.Range.Start)
		end, ok2 := positionByteOffset(src, idx, e.Range.End)
		if !ok1 || !ok2 || start > end {
			t.Fatalf("invalid TextEdit range %+v", e.Range)
		}
		raw = append(raw, byteEdit{start: start, end: end, text: e.NewText})
	}
	slices.SortFunc(raw, func(a, b byteEdit) int {
		return cmp.Compare(b.start, a.start)
	})
	out := slices.Clone(src)
	for _, e := range raw {
		tail := slices.Clone(out[e.end:])
		out = append(out[:e.start], []byte(e.text)...)
		out = append(out, tail...)
	}
	return string(out)
}

func positionByteOffset(src []byte, idx lineIndex, p Position) (int, bool) {
	if p.Line < 0 || p.Line >= len(idx.starts) {
		return 0, false
	}
	lineStart := idx.starts[p.Line]
	lineEnd := len(src)
	if p.Line+1 < len(idx.starts) {
		lineEnd = idx.starts[p.Line+1]
	}
	curUTF16 := 0
	off := lineStart
	for off < lineEnd && curUTF16 < p.Character {
		b := src[off]
		if b < 0x80 {
			curUTF16++
			off++
			continue
		}
		// Decode UTF-8 sequence length and UTF-16 code units.
		var size int
		switch {
		case b&0xe0 == 0xc0:
			size = 2
		case b&0xf0 == 0xe0:
			size = 3
		case b&0xf8 == 0xf0:
			size = 4
		default:
			return 0, false
		}
		if off+size > lineEnd {
			return 0, false
		}
		if size == 4 {
			curUTF16 += 2
		} else {
			curUTF16++
		}
		off += size
	}
	return off, curUTF16 == p.Character
}

func TestCodeActionsAtomicMultiSpanAndRefusals(t *testing.T) {
	t.Run("multi-op atomic rewrite compiles cleanly after applying edits", func(t *testing.T) {
		const src = `package p

import "sync/atomic"

var counter int64

func step(v int64) int64 {
	atomic.StoreInt64(&counter, v)
	_ = atomic.AddInt64(&counter, 1)
	_ = atomic.CompareAndSwapInt64(&counter, 1, 2)
	return atomic.LoadInt64(&counter)
}
`
		f := writeAtomicFixture(t, "multi_atomic.lgo", src)
		diags := byAtomicRule(t, diagnostics(t, f), "portability::atomic_plain_int64")
		if len(diags) != 1 || len(diags[0].AutofixCandidates) != 1 || len(diags[0].AutofixCandidates[0].Edits) != 4 {
			t.Fatalf("expected 1 diagnostic with 4 companion edits, got %+v", diags)
		}

		// Triggering CodeActions at a call site (not just the declaration) also offers the quickfix.
		callRange := Range{Start: startOf(t, f.src, "atomic.AddInt64"), End: endOf(t, f.src, "atomic.AddInt64")}
		actions := CodeActions(diags, f.src, callRange)
		if len(actions) != 1 {
			t.Fatalf("CodeActions at call site returned %d actions, want 1: %+v", len(actions), actions)
		}
		var edits []TextEdit
		for _, es := range actions[0].Edit.Changes {
			edits = es
		}
		if len(edits) != 5 {
			t.Fatalf("got %d TextEdits, want 5: %+v", len(edits), edits)
		}
		rewritten := applyTextEdits(t, f.src, edits)
		const want = `package p

import "sync/atomic"

var counter atomic.Int64

func step(v int64) int64 {
	counter.Store(v)
	_ = counter.Add(1)
	_ = counter.CompareAndSwap(1, 2)
	return counter.Load()
}
`
		if rewritten != want {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, want)
		}
		fixed := writeAtomicFixture(t, "multi_atomic_fixed.lgo", rewritten)
		for _, d := range diagnostics(t, fixed) {
			t.Fatalf("rewritten source emitted diagnostic: %+v", d)
		}
	})

	t.Run("rejects multi-span candidate with overlapping or remapped companion edit", func(t *testing.T) {
		src := []byte("package p\n\nimport \"sync/atomic\"\n\nvar plain int64\n//line fake.lgo:1\nfunc f() int64 { return atomic.LoadInt64(&plain) }\n")
		d := Diagnostic{
			SchemaVersion: "1.0",
			Severity:      "warn",
			RuleID:        "portability::atomic_plain_int64",
			File:          "/w/remapped.lgo",
			Span:          Span{StartLine: 5, StartCol: 11, EndLine: 5, EndCol: 16},
			Message:       "m",
			AutofixCandidates: []Fix{{
				Description: "declare plain as atomic.Int64",
				Replacement: "atomic.Int64",
				Edits: []SpanEdit{{
					Span:        Span{StartLine: 7, StartCol: 25, EndLine: 7, EndCol: 49},
					Replacement: "plain.Load()",
				}},
			}},
		}
		if actions := CodeActions([]Diagnostic{d}, src, wholeFile); len(actions) != 0 {
			t.Fatalf("expected remapped companion edit to be refused, got %+v", actions)
		}

		overlapSrc := []byte("package p\n\nimport \"sync/atomic\"\n\nvar plain int64\n")
		dOverlap := Diagnostic{
			SchemaVersion: "1.0",
			Severity:      "warn",
			RuleID:        "portability::atomic_plain_int64",
			File:          "/w/overlap.lgo",
			Span:          Span{StartLine: 5, StartCol: 11, EndLine: 5, EndCol: 16},
			Message:       "m",
			AutofixCandidates: []Fix{{
				Description: "declare plain as atomic.Int64",
				Replacement: "atomic.Int64",
				Edits: []SpanEdit{{
					Span:        Span{StartLine: 5, StartCol: 5, EndLine: 5, EndCol: 14},
					Replacement: "plain.Load()",
				}},
			}},
		}
		if actions := CodeActions([]Diagnostic{dOverlap}, overlapSrc, wholeFile); len(actions) != 0 {
			t.Fatalf("expected overlapping companion edit to be refused, got %+v", actions)
		}
	})
}

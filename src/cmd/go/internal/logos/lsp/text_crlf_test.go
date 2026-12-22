// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"testing"
)

func TestCRLFEndOfLineStaysBeforeTheBreak(t *testing.T) {
	doc := newText([]byte("a\r\nb\n"))
	if got := doc.offset(Position{Line: 0, Character: 2}); got != 1 {
		t.Fatalf("offset of line 0 char 2 = %d, want 1 before the carriage return", got)
	}
	if got := doc.position(1); got != (Position{Line: 0, Character: 1}) {
		t.Fatalf("position of 1 = %v, want {0 1}", got)
	}
	after := doc.replace(doc.offset(Position{Line: 0, Character: 1}), doc.offset(Position{Line: 0, Character: 1}), "x")
	if string(after.data) != "ax\r\nb\n" {
		t.Fatalf("insert at line 0 char 1 = %q, want %q", after.data, "ax\r\nb\n")
	}
}

func TestBareCRIsALineEnding(t *testing.T) {
	doc := newText([]byte("a\r"))
	if got := doc.position(1); got != (Position{Line: 0, Character: 1}) {
		t.Errorf("position of the carriage return = %v, want {0 1}", got)
	}
	if got := doc.position(2); got != (Position{Line: 1, Character: 0}) {
		t.Errorf("position after the carriage return = %v, want {1 0}", got)
	}
	if off, ok := doc.checkedOffset(Position{Line: 1, Character: 0}); !ok || off != 2 {
		t.Errorf("checkedOffset of line 1 character 0 = %d, %v, want 2, true", off, ok)
	}
	changed, ok := applyChanges(doc, []contentChange{{
		Range: &Range{Start: Position{Line: 1}, End: Position{Line: 1}},
		Text:  "x",
	}})
	if !ok {
		t.Fatal("insert after a bare carriage return was rejected")
	}
	if got := string(changed.data); got != "a\rx" {
		t.Errorf("insert after a bare carriage return = %q, want %q", got, "a\rx")
	}
	mixed := newText([]byte("a\rb\r\nc\n"))
	if got := mixed.position(2); got != (Position{Line: 1, Character: 0}) {
		t.Errorf("position after a bare carriage return = %v, want {1 0}", got)
	}
	if got := mixed.position(5); got != (Position{Line: 2, Character: 0}) {
		t.Errorf("position after a carriage return and newline = %v, want {2 0}", got)
	}
}

func TestSplitCRLFBatchedEdits(t *testing.T) {
	doc := newText([]byte("a\nb"))
	changed, ok := applyChanges(doc, []contentChange{
		{
			Range: &Range{Start: Position{Line: 0, Character: 1}, End: Position{Line: 0, Character: 1}},
			Text:  "\r",
		},
		{
			Range: &Range{Start: Position{Line: 1, Character: 0}, End: Position{Line: 1, Character: 0}},
			Text:  "x",
		},
	})
	if !ok {
		t.Fatal("batched inserts splitting a line ending were rejected")
	}
	if got := string(changed.data); got != "a\r\nxb" {
		t.Errorf("batched inserts = %q, want %q", got, "a\r\nxb")
	}

	doc = newText([]byte("package p;\rvar X = 1\n"))
	changed, ok = applyChanges(doc, []contentChange{
		{
			Range: &Range{Start: Position{Line: 1, Character: 0}, End: Position{Line: 1, Character: 0}},
			Text:  "\n",
		},
		{
			Range: &Range{Start: Position{Line: 1, Character: 4}, End: Position{Line: 1, Character: 5}},
			Text:  "Y",
		},
	})
	if !ok {
		t.Fatal("batched insert and replace splitting a line ending were rejected")
	}
	if got := string(changed.data); got != "package p;\r\nvar Y = 1\n" {
		t.Errorf("batched insert and replace = %q, want %q", got, "package p;\r\nvar Y = 1\n")
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import "testing"

func TestCodeActionsPhysicalDirectiveBounds(t *testing.T) {
	d := Diagnostic{
		File: "/w/main.lgo", SchemaVersion: DiagnosticVersion, Severity: "deny", RuleID: "slop::discarded_error",
		Span:              Span{StartLine: 3, StartCol: 2, EndLine: 3, EndCol: 5},
		AutofixCandidates: []Fix{{Description: "add ? to propagate the error", Replacement: "f()?"}},
	}
	t.Run("backwards directive in another file", func(t *testing.T) {
		src := []byte(`package p
func run() error {
	f()
//line other.lgo:3:1
	g()
	return nil
}
`)
		actions := CodeActions([]Diagnostic{d}, src, wholeFile)
		if len(actions) != 1 {
			t.Fatalf("got %d actions, want one for the physical call above the directive: %+v", len(actions), actions)
		}
		want := Range{Start: startOf(t, src, "f()"), End: endOf(t, src, "f()")}
		checkEdit(t, actions[0], TextEdit{Range: want, NewText: "f()?"})
	})
	t.Run("quoted comment opener before same-file directive", func(t *testing.T) {
		src := []byte(`package p
func run() error {
	g()
	_ = $"{"/*"}"
//line main.lgo:3:1
	f()
	return nil
}
`)
		if actions := CodeActions([]Diagnostic{d}, src, wholeFile); len(actions) != 0 {
			t.Fatalf("logical f() fix would overwrite physical g(), want no actions: %+v", actions)
		}
	})
}

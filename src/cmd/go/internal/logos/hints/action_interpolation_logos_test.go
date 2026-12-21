// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import "testing"

func TestCodeActionsInterpolationDirectiveScope(t *testing.T) {
	const prefix = `package p
func run() error {
	g()
	_ = $"{/*line other.lgo:20:1*/1}"
`
	d := Diagnostic{
		File: "/w/main.lgo", SchemaVersion: DiagnosticVersion, Severity: "deny", RuleID: "slop::discarded_error",
		Span:              Span{StartLine: 3, StartCol: 2, EndLine: 3, EndCol: 5},
		AutofixCandidates: []Fix{{Description: "add ? to propagate the error", Replacement: "f()?"}},
	}
	src := []byte(prefix + `//line :3:1
	f()
	return nil
}
`)
	if actions := CodeActions([]Diagnostic{d}, src, wholeFile); len(actions) != 0 {
		t.Fatalf("unnamed directive maps f() onto g() at 3:2-3:5: %+v", actions)
	}

	src = []byte(prefix + `//line other.lgo:3:1
	f()
	return nil
}
`)
	d.AutofixCandidates[0].Replacement = "g()?"
	actions := CodeActions([]Diagnostic{d}, src, wholeFile)
	if len(actions) != 1 {
		t.Fatalf("want one physical g() edit, got %+v", actions)
	}
	checkEdit(t, actions[0], TextEdit{
		Range:   Range{Start: Position{Line: 2, Character: 1}, End: Position{Line: 2, Character: 4}},
		NewText: "g()?",
	})
}

func TestCodeActionsNestedInterpolationRemap(t *testing.T) {
	d := Diagnostic{
		File: "/w/main.lgo", SchemaVersion: DiagnosticVersion, Severity: "deny", RuleID: "slop::discarded_error",
		Span:              Span{StartLine: 4, StartCol: 2, EndLine: 4, EndCol: 5},
		AutofixCandidates: []Fix{{Description: "add ? to propagate the error", Replacement: "f()?"}},
	}
	for _, tc := range []struct {
		name string
		expr string
	}{
		{"escaped quote", `"\"}/*"`},
		{"rune", `'}'`},
		{"raw string", "`}//line main.lgo:1:1`"},
		{"quoted string", `"}/*"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prefix := `package p
func run() error {
	_ = $"outer {{ }} /* {$"inner //line main.lgo:1:1 {` + tc.expr + `} /*" + "/*"} //"
`
			t.Run("physical", func(t *testing.T) {
				src := []byte(prefix + `	f()
//line other.lgo:4:1
	g()
	return nil
}
`)
				actions := CodeActions([]Diagnostic{d}, src, wholeFile)
				if len(actions) != 1 {
					t.Fatalf("want one action for physical f(), got %+v", actions)
				}
				want := Range{Start: startOf(t, src, "f()"), End: endOf(t, src, "f()")}
				checkEdit(t, actions[0], TextEdit{Range: want, NewText: "f()?"})
			})
			for _, remap := range []struct {
				name string
				text string
			}{
				{"same file", "//line main.lgo:4:1\n"},
				{"return to original file", "//line other.lgo:20:1\n\th()\n//line main.lgo:4:1\n"},
			} {
				t.Run(remap.name, func(t *testing.T) {
					src := []byte(prefix + "\tg()\n" + remap.text + `	f()
	return nil
}
`)
					if actions := CodeActions([]Diagnostic{d}, src, wholeFile); len(actions) != 0 {
						t.Fatalf("logical f() fix would overwrite physical g(), want no actions: %+v", actions)
					}
				})
			}
		})
	}
}

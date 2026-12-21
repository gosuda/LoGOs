// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import "testing"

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

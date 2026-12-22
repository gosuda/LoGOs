// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"path/filepath"
	"testing"
)

func TestCodeActionsEquivalentDirectiveNames(t *testing.T) {
	abs, err := filepath.Abs("main.lgo")
	if err != nil {
		t.Fatal(err)
	}
	unclean := filepath.Dir(abs) + filepath.FromSlash("/./main.lgo")
	for _, tc := range []struct {
		name, file, directive, replacement string
	}{
		{"relative to dot relative", "main.lgo", "./main.lgo", "f()?"},
		{"dot relative to relative", "./main.lgo", "main.lgo", "f()?"},
		{"relative to absolute", "main.lgo", abs, "f()?"},
		{"dot relative to absolute", "./main.lgo", abs, "f()?"},
		{"absolute to relative", abs, "main.lgo", "f()?"},
		{"absolute to dot relative", abs, "./main.lgo", "f()?"},
		{"absolute to unclean absolute", abs, unclean, "f()?"},
		{"unclean absolute to absolute", unclean, abs, "f()?"},
		{"distinct filename", "/w/main.lgo", "/w/other.lgo", "g()?"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := []byte(`package p
func run() error {
	g()

//line ` + tc.directive + `:3:1
	f()
	return nil
}
`)
			d := Diagnostic{
				File: tc.file, SchemaVersion: DiagnosticVersion, Severity: "deny", RuleID: "slop::discarded_error",
				Span:              Span{StartLine: 3, StartCol: 2, EndLine: 3, EndCol: 5},
				AutofixCandidates: []Fix{{Description: "add ? to propagate the error", Replacement: tc.replacement}},
			}
			actions := CodeActions([]Diagnostic{d}, src, wholeFile)
			if tc.replacement == "f()?" {
				if len(actions) != 0 {
					t.Fatalf("logical f() fix would overwrite physical g(), want no actions: %+v", actions)
				}
				return
			}
			if len(actions) != 1 {
				t.Fatalf("want one action for physical g(), got %+v", actions)
			}
			want := Range{Start: startOf(t, src, "g()"), End: endOf(t, src, "g()")}
			checkEdit(t, actions[0], TextEdit{Range: want, NewText: "g()?"})
		})
	}
}

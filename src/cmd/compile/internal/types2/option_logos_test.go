// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2_test

import (
	"cmd/compile/internal/syntax"
	"slices"
	"strings"
	"testing"

	. "cmd/compile/internal/types2"
)

func TestLogosOptionalMethodSelection(t *testing.T) {
	const src = `package p
type Inner struct{}
func (Inner) Value() int { return 1 }
type Outer struct{ *Inner }
func f(v Outer?) { _ = v?.Value() }
`
	file, err := syntax.Parse(syntax.NewFileBase("p.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatal(err)
	}
	info := &Info{Selections: make(map[*syntax.SelectorExpr]*Selection)}
	conf := Config{Logos: true}
	pkg, err := conf.Check("p", []*syntax.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Selections) != 1 {
		t.Fatalf("got %d selections, want 1", len(info.Selections))
	}
	for _, sel := range info.Selections {
		if sel.Kind() != MethodVal || !sel.Indirect() || sel.Recv() != pkg.Scope().Lookup("Outer").Type() ||
			sel.Obj().Name() != "Value" || !slices.Equal(sel.Index(), []int{0, 0}) {
			t.Errorf("unexpected selection %v, indirect %v, index %v", sel, sel.Indirect(), sel.Index())
		}
	}
}

func TestLogosOptionalImportedReservedSelectors(t *testing.T) {
	depFile := mustParse(`package dep
	type Model struct { Logos_Value int }
	func (Model) Logos_Method() int { return 1 }
`)
	dep, err := new(Config).Check("example.com/dep", []*syntax.File{depFile}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, arg, selector string
		wantReserved        bool
	}{
		{"optional", "Model?", "?.", false},
		{"plain", "Model", ".", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package caller
import "example.com/dep"
type Model = dep.Model
func f(m ` + tc.arg + `) {
	_ = m` + tc.selector + `Logos_Value
	_ = m` + tc.selector + `Logos_Method()
}
`
			file, err := syntax.Parse(syntax.NewFileBase("caller.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
			if err != nil {
				t.Fatal(err)
			}
			var errs []error
			conf := Config{Logos: true, Importer: testImporter{"example.com/dep": dep}, Error: func(err error) { errs = append(errs, err) }}
			info := &Info{Uses: make(map[*syntax.Name]Object)}
			conf.Check("example.com/caller", []*syntax.File{file}, info)
			if !tc.wantReserved {
				if len(errs) != 0 {
					t.Errorf("optional selectors failed: %v", errs)
				}
				syntax.Inspect(file, func(n syntax.Node) bool {
					sel, ok := n.(*syntax.OptSelectExpr)
					if !ok {
						return true
					}
					model := dep.Scope().Lookup("Model").Type()
					want, _, _ := LookupFieldOrMethod(model, false, nil, sel.Sel.Value)
					if got := info.Uses[sel.Sel]; want == nil || got != want {
						t.Errorf("optional selector %s resolved to %v, want %v", sel.Sel.Value, got, want)
					}
					return true
				})
				return
			}
			for _, name := range []string{"Logos_Value", "Logos_Method"} {
				found := false
				for _, err := range errs {
					found = found || strings.Contains(err.Error(), "[correctness::reserved_identifier] identifier "+name+" is reserved")
				}
				if !found {
					t.Errorf("plain selector %s did not report reserved identifier: %v", name, errs)
				}
			}
		})
	}
}

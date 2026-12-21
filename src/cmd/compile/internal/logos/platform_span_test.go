// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// platformSpanSource is the shape of test/logos/run/region_list.lgo that
// broke the eject text: a for-post statement assigning a field read to a
// pointer variable whose declared type forces a MustNonNil check. The
// post statement has no terminator, so a span scanner that eats the loop
// brace wraps the body into the check call.
const platformSpanSource = `package main

type node struct {
	next *node
	v    int
}

func mk[T any]() *T {
	return new(T)
}

func f() {
	head := mk[node]()
	tail := head
	for i := 0; i < 2; i++ {
		n := mk[node]()
		tail.next = n
		tail = n
	}
	tail.next = head
	for h := head.next; h != head; h = h.next {
		_ = h.v
	}
}
`

// TestPlatformSpanEnclosesOperand lowers the for-post shape and asserts
// the lowered text parses and each MustNonNil wrapper encloses exactly
// its recorded operand.
func TestPlatformSpanEnclosesOperand(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platform_span.lgo")
	if err := os.WriteFile(path, []byte(platformSpanSource), 0666); err != nil {
		t.Fatal(err)
	}
	var perrs []error
	f, err := syntax.ParseFile(path, func(err error) { perrs = append(perrs, err) }, nil, syntax.CheckBranches|syntax.LogosMode)
	if err != nil {
		t.Fatal(errors.Join(append(perrs, err)...))
	}
	info := &types2.Info{
		Defs:       make(map[*syntax.Name]types2.Object),
		Uses:       make(map[*syntax.Name]types2.Object),
		Types:      make(map[syntax.Expr]types2.TypeAndValue),
		Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
		Scopes:     make(map[syntax.Node]*types2.Scope),
	}
	var cerrs []error
	conf := types2.Config{
		Error: func(err error) {
			if types2.LogosWarnOnly(err) {
				return
			}
			cerrs = append(cerrs, err)
		},
		Logos: true,
	}
	data := []byte(platformSpanSource)
	files := []*syntax.File{f}
	src := map[*syntax.File][]byte{f: data}
	pkg, _ := conf.Check("main", files, info)
	if err := errors.Join(cerrs...); err != nil {
		t.Fatalf("type check: %v", err)
	}
	_, edits := Lower(pkg, info, files, src)
	out, err := ApplyEdits(data, f.Pos().FileBase(), edits[f])
	if err != nil {
		t.Fatalf("ApplyEdits: %v", err)
	}
	reparseLowered(t, "platform_span.lgo", out)
	text := string(out)
	for _, want := range []string{`MustNonNil(n, "*main.node", &`, `MustNonNil(h.next, "*main.node", &`} {
		if !strings.Contains(text, want) {
			t.Errorf("lowered text misses %q:\n%s", want, text)
		}
	}
	for _, bad := range []string{"MustNonNil(n {", "MustNonNil(h.next {"} {
		if strings.Contains(text, bad) {
			t.Errorf("lowered text wraps past its operand %q:\n%s", bad, text)
		}
	}
}

const platformCommaOkSource = `package main

type Holder struct {
	q *int
	m map[int]*int
}

type node struct {
	next *node
}

func mk[T any]() *T {
	return new(T)
}

func useN(p *node) {}

func f() {
	p := mk[Holder]()
	p.m = map[int]*int{}
	v := new(int)
	var ok bool
	v, ok = p.m[0]
	_ = v
	_ = ok
	w := new(int)
	w = p.q
	_ = w
	g := mk[node]()
	useN(g.next)
	useN(mk[node]().next)
}
`

func TestPlatformCommaOkKeepsTwoResults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "platform_commaok.lgo")
	if err := os.WriteFile(path, []byte(platformCommaOkSource), 0666); err != nil {
		t.Fatal(err)
	}
	var perrs []error
	f, err := syntax.ParseFile(path, func(err error) { perrs = append(perrs, err) }, nil, syntax.CheckBranches|syntax.LogosMode)
	if err != nil {
		t.Fatal(errors.Join(append(perrs, err)...))
	}
	info := &types2.Info{
		Defs:       make(map[*syntax.Name]types2.Object),
		Uses:       make(map[*syntax.Name]types2.Object),
		Types:      make(map[syntax.Expr]types2.TypeAndValue),
		Selections: make(map[*syntax.SelectorExpr]*types2.Selection),
		Scopes:     make(map[syntax.Node]*types2.Scope),
	}
	var cerrs []error
	conf := types2.Config{
		Error: func(err error) {
			if types2.LogosWarnOnly(err) {
				return
			}
			cerrs = append(cerrs, err)
		},
		Logos: true,
	}
	data := []byte(platformCommaOkSource)
	files := []*syntax.File{f}
	src := map[*syntax.File][]byte{f: data}
	pkg, _ := conf.Check("main", files, info)
	if err := errors.Join(cerrs...); err != nil {
		t.Fatalf("type check: %v", err)
	}
	_, edits := Lower(pkg, info, files, src)
	out, err := ApplyEdits(data, f.Pos().FileBase(), edits[f])
	if err != nil {
		t.Fatalf("ApplyEdits: %v", err)
	}
	reparseLowered(t, "platform_commaok.lgo", out)
	var lookup, checked bool
	syntax.Inspect(f, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.AssignStmt:
			if _, ok := syntax.Unparen(n.Rhs).(*syntax.IndexExpr); ok && len(syntax.UnpackListExpr(n.Lhs)) == 2 {
				lookup = true
			}
		case *syntax.ReturnStmt:
			if n.Results == nil {
				return true
			}
			values := syntax.UnpackListExpr(n.Results)
			if len(values) == 2 && strings.Contains(renderExpr(values[0]), "MustNonNil(") {
				checked = true
			}
		}
		return true
	})
	if !lookup || !checked {
		t.Errorf("native tree must bind both lookup results and check the pointer before returning them")
	}
	text := string(out)
	if strings.Count(text, "p.m[0]") != 1 || !strings.Contains(text, ":= p.m[0]; return _logos_rt.MustNonNil(") {
		t.Errorf("eject must check the value of a single comma-ok lookup:\\n%s", text)
	}
	if !strings.Contains(text, "_logos_rt.MustNonNil(p.q") {
		t.Errorf("lowered text misses the single-destination check:\n%s", text)
	}
	if !strings.Contains(text, "_logos_rt.MustNonNil(mk[node]().next") {
		t.Errorf("lowered text misses the call-rooted check:\n%s", text)
	}
}

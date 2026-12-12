// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2_test

import (
	"cmd/compile/internal/syntax"
	"strings"
	"testing"

	. "cmd/compile/internal/types2"
)

func TestLogosGoNilArguments(t *testing.T) {
	dep := mustParse(`package g
func Put[T any](dst *T, v T) { *dst = v }
func PutMany[T any](dst *T, v ...T) { *dst = v[0] }
func Take(p *int) {}
func Id[T any](v T) T { return v }
func Pointers[T any](p *T, rest ...*T) {}
type Box[T any] struct{}
func (*Box[T]) Set(v T) {}
func (*Box[T]) Holds(p *int) bool { return p == nil }
`)
	pkg, err := new(Config).Check("example.org/g", []*syntax.File{dep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, body string }{
		{"inferred", `p := new(int); g.Put(&p, nil /* ERROR "nil_to_nonnil" */); _ = *p`},
		{"inferredOption", `p := new(int); var absent *int? = nil; g.Put(&p, absent /* ERROR "does not match inferred type" */)`},
		{"explicit", `p := new(int); g.Put[*int](&p, nil /* ERROR "nil_to_nonnil" */)`},
		{"variadic", `p := new(int); g.PutMany(&p, p, nil /* ERROR "nil_to_nonnil" */)`},
		{"receiverParameter", `b := &g.Box[*int]{}; b.Set(nil /* ERROR "nil_to_nonnil" */)`},
		{"tuple", `g.Id[(*int, int)]((nil /* ERROR "nil_to_nonnil" */, 1))`},
		{"callback", `g.Id[(func(int) int, int)]((x => local(nil /* ERROR "nil_to_nonnil" */), 1))`},
		{"composite", `g.Id([]*int{nil /* ERROR "nil_to_nonnil" */})`},
		{"reassigned", `f := g.Take; f = take; f(nil /* ERROR "nil_to_nonnil" */)`},
		{"methodValue", `b := &g.Box[int]{}; f := b.Holds; _ = f(nil /* ERROR "nil_to_nonnil" */)`},
		{"methodExpression", `_ = (*Outer).Holds(nil /* ERROR "nil_to_nonnil" */, nil)`},
		{"optional", `var b *g.Box[int]? = nil; _ = b?.Holds(nil /* ERROR "nil_to_nonnil" */)`},
		{"declaredPointer", `g.Pointers[int](nil, nil, nil); g.Pointers(new(int), nil); g.Take((nil))`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package caller
import "example.org/g"
type Outer struct { g.Box[int] }
func local(p *int) int { return *p }
func take(p *int) { _ = *p }
func call() { ` + tc.body + ` }`
			testFiles(t, []string{"call.lgo"}, [][]byte{[]byte(src)}, 0, false, func(conf *Config) {
				conf.Importer = testImporter{"example.org/g": pkg}
			})
		})
	}
}

func TestLogosGoMethodWithoutSelections(t *testing.T) {
	for _, info := range []*Info{nil, {}} {
		files, errs := parseFiles(t, []string{"call.lgo"}, [][]byte{
			[]byte(`package p; import "sync/atomic"; func f() { var a atomic.Pointer[int]; a.Store(nil); a.CompareAndSwap(a.Swap(nil), nil); (*atomic.Pointer[int]).Store(&a, nil) }`),
		}, syntax.LogosMode)
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		conf := Config{Logos: true, Importer: defaultImporter()}
		if _, err := conf.Check("p", files, info); err != nil {
			t.Fatal(err)
		}
		if info != nil && info.Selections != nil {
			t.Error("Check returned unrequested selections")
		}
	}
}

func TestLogosGoInterfaceWithoutSelections(t *testing.T) {
	dep := mustParse(`package g; type Sink interface { Put(*int) }`)
	g, err := new(Config).Check("example.org/g", []*syntax.File{dep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range []*Info{nil, {}} {
		files, errs := parseFiles(t, []string{"call.lgo"}, [][]byte{[]byte(`package p
import "example.org/g"
type S struct{}
func (S) Put(p *int) { println(*p) }
func send(h g.Sink, p *int?) { h.Put(p) }
func run() { send(S{}, nil) }`)}, syntax.LogosMode)
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		conf := Config{Logos: true, Importer: testImporter{"example.org/g": g}}
		if _, err := conf.Check("p", files, info); err == nil || !strings.Contains(err.Error(), "nil_deref_unproven") {
			t.Errorf("unproven optional in interface call (nil Info: %t): %v", info == nil, err)
		}
	}
}

func TestLogosGoFieldBailout(t *testing.T) {
	dep := mustParse(`package g; type Box struct { N int }; var Nil *int`)
	g, err := new(Config).Check("example.org/g", []*syntax.File{dep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	files, errs := parseFiles(t, []string{"bad.lgo", "store.lgo"}, [][]byte{
		[]byte(`package p; import "example.org/g"; func bad() { var b g.Box; b.N = "bad" }`),
		[]byte(`package p; import "example.org/g"; var p *int = g.Nil`),
	}, syntax.LogosMode)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	conf := Config{Logos: true, Importer: testImporter{"example.org/g": g}}
	info := new(Info)
	check := NewChecker(&conf, NewPackage("p", "p"), info)
	if err := check.Files(files[:1]); err == nil || !strings.Contains(err.Error(), "as int value in assignment") {
		t.Fatalf("first field assignment: %v", err)
	}
	if err := check.Files(files[1:]); err != nil {
		t.Fatal(err)
	}
	store := files[1].DeclList[1].(*syntax.VarDecl).Values
	if site, ok := info.LogosChecks[store]; !ok || !Identical(site.Target, NewPointer(Typ[Int])) {
		t.Errorf("missing non-nil *int store check after failed field assignment: %v", site)
	}
}

func TestLogosGoReusedSelector(t *testing.T) {
	dep := mustParse(`package g; type A struct{}; func (A) Put(*int) {}`)
	g, err := new(Config).Check("example.org/g", []*syntax.File{dep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, info := range []*Info{nil, {}} {
		files, errs := parseFiles(t, []string{"bad.lgo", "next.lgo"}, [][]byte{
			[]byte(`package p; import "example.org/g"; func bad(x g.A) { _ = x.Put; _ = missing }`),
			[]byte(`package p; func next(x struct{ Put func(*int) }) { x.Put(nil) }`),
		}, syntax.LogosMode)
		if len(errs) != 0 {
			t.Fatal(errs)
		}
		bad := files[0].DeclList[1].(*syntax.FuncDecl).Body
		next := files[1].DeclList[0].(*syntax.FuncDecl).Body
		call := next.List[0].(*syntax.ExprStmt).X.(*syntax.CallExpr)
		call.Fun = bad.List[0].(*syntax.AssignStmt).Rhs
		conf := Config{Logos: true, Importer: testImporter{"example.org/g": g}}
		check := NewChecker(&conf, NewPackage("p", "p"), info)
		if err := check.Files(files[:1]); err == nil || !strings.Contains(err.Error(), "undefined: missing") {
			t.Fatalf("first file: %v", err)
		}
		if err := check.Files(files[1:]); err == nil || !strings.Contains(err.Error(), "nil_to_nonnil") {
			t.Errorf("indirect function field after failure (nil Info: %t): %v", info == nil, err)
		}
	}
}

func TestLogosGoCallBailout(t *testing.T) {
	dep := mustParse(`package g; var Nil *int; func Pick[T any](v T, n int) {}`)
	g, err := new(Config).Check("example.org/g", []*syntax.File{dep}, nil)
	if err != nil {
		t.Fatal(err)
	}
	files, errs := parseFiles(t, []string{"bad.lgo", "store.lgo", "arg.lgo"}, [][]byte{
		[]byte(`package p; import "example.org/g"; func bad() { g.Pick(new(int), "bad") }`),
		[]byte(`package p; import "example.org/g"; var p *int = g.Nil`),
		[]byte(`package p; func local(*int) {}; func next() { var absent *int? = nil; local(absent) }`),
	}, syntax.LogosMode)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	conf := Config{Logos: true, Importer: testImporter{"example.org/g": g}}
	info := new(Info)
	check := NewChecker(&conf, NewPackage("p", "p"), info)
	if err := check.Files(files[:1]); err == nil || !strings.Contains(err.Error(), "argument to g.Pick") {
		t.Fatalf("first argument check: %v", err)
	}
	if err := check.Files(files[1:2]); err != nil {
		t.Fatal(err)
	}
	store := files[1].DeclList[1].(*syntax.VarDecl).Values
	if site, ok := info.LogosChecks[store]; !ok || !Identical(site.Target, NewPointer(Typ[Int])) {
		t.Errorf("missing non-nil *int store check after failed generic call: %v", site)
	}
	if err := check.Files(files[2:]); err == nil || !strings.Contains(err.Error(), "nil_deref_unproven") {
		t.Fatalf("optional argument after failed Go call: %v", err)
	}
}

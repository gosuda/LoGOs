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

func TestLogosGoCallBailout(t *testing.T) {
	files, errs := parseFiles(t, []string{"bad.lgo", "next.lgo"}, [][]byte{
		[]byte(`package p; import ("io"; "log/slog"); func bad() { slog.NewTextHandler(io.Discard, 1) }`),
		[]byte(`package p; var p *int = nil`),
	}, syntax.LogosMode)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	conf := Config{Logos: true, Importer: defaultImporter()}
	check := NewChecker(&conf, NewPackage("p", "p"), nil)
	if err := check.Files(files[:1]); err == nil || !strings.Contains(err.Error(), "*slog.HandlerOptions") {
		t.Fatalf("first argument check: %v", err)
	}
	if err := check.Files(files[1:]); err == nil || !strings.Contains(err.Error(), "nil_to_nonnil") {
		t.Fatalf("non-nil declaration after failed call: %v", err)
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ctfe

import (
	"cmd/compile/internal/syntax"
	"strconv"
	"strings"
	"testing"
)

func reuseProgram(b *testing.B, decl, expr string) (*fakeHost, syntax.Expr) {
	b.Helper()
	src := "package p\n" + decl + "\nvar _ = " + expr
	file, err := syntax.Parse(syntax.NewFileBase("reuse.go"), strings.NewReader(src), nil, nil, 0)
	if err != nil {
		b.Fatal(err)
	}
	f := file.DeclList[0].(*syntax.FuncDecl)
	fn := &Func{Name: f.Name.Value, Const: true, Body: f.Body, Results: []*Type{stmtIntT}}
	for _, param := range f.Type.ParamList {
		fn.Params = append(fn.Params, Param{Decl: param.Name, Type: stmtIntT})
	}
	h := &fakeHost{funcs: map[string]*Func{fn.Name: fn}}
	return h, file.DeclList[1].(*syntax.VarDecl).Values
}

func benchmarkReuseHits(b *testing.B, locals int, decl, expr string) {
	b.Helper()
	h, x := reuseProgram(b, decl, expr)
	e := evaluator{h: h, cfg: Config{}.withDefaults()}
	fr := e.top()
	e.frames = []*frame{fr}
	for i := range locals {
		e.declare(fr, "v"+strconv.Itoa(i), BoolValue(true, stmtBoolT))
	}
	v, err := e.evalExpr(fr, x)
	if err != nil || v.Int64() != 7 || e.memo == nil || e.memo.reads != 0 || e.steps < minReuseSteps {
		b.Fatalf("expected reusable call returning 7: %v, %v", v, err)
	}
	steps := e.steps
	b.ReportAllocs()
	for b.Loop() {
		e.steps = 0
		for range 64 {
			v, err := e.evalExpr(fr, x)
			if err != nil || v.Int64() != 7 {
				b.Fatalf("%s: %v, %v", expr, v, err)
			}
		}
		if e.steps != 64*steps {
			b.Fatalf("charged %d steps, want %d", e.steps, 64*steps)
		}
	}
}

func BenchmarkReuseCaller(b *testing.B) {
	for _, locals := range []int{0, 128} {
		b.Run(strconv.Itoa(locals), func(b *testing.B) {
			benchmarkReuseHits(b, locals, "func F() int { for range 32 {}; return 7 }", "F()")
		})
	}
}

func BenchmarkReuseCardinality(b *testing.B) {
	for _, n := range []int{0, 1, 2, 32} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			decl := "func F(x int) int { for range 32 {}; return x+1 }"
			if n == 0 {
				decl = "func F(x int) int { return x+1 }"
			}
			calls := make([]string, max(1, n))
			for i := range calls {
				calls[i] = "F(" + strconv.Itoa(i) + ")"
			}
			h, x := reuseProgram(b, decl, strings.Join(calls, "+"))
			want := int64(len(calls) * (len(calls) + 1) / 2)
			b.ReportAllocs()
			for b.Loop() {
				v, _, err := Eval(h, Config{}, x)
				if err != nil || v.Int64() != want {
					b.Fatalf("%d admissions: got %v, %v, want %d", n, v, err, want)
				}
			}
		})
	}
}

func BenchmarkReuseHit(b *testing.B) {
	benchmarkReuseHits(b, 0, "func F(x int) int { for range 32 {}; return x+1 }", "F(6)")
}

func BenchmarkReuseRejected(b *testing.B) {
	typ := BasicType("string")
	fn := &Func{
		Const:   true,
		Body:    &syntax.BlockStmt{},
		Params:  []Param{{Decl: &syntax.Name{Value: "s"}, Type: typ}},
		Results: []*Type{stmtIntT},
	}
	fr := &frame{fn: fn, scopes: []map[string]Value{{"s": StringValue("abc", typ)}}}
	e := evaluator{frames: []*frame{fr}}
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := e.reuseKey(fr); ok {
			b.Fatal("string parameter accepted for call reuse")
		}
	}
}

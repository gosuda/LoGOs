// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ctfe

import (
	"cmd/compile/internal/syntax"
	"math/big"
	"strings"
	"testing"
)

const sumSource = `package p
func Sum(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s += i
	}
	return s
}`

func TestCallReuseChargesEveryStep(t *testing.T) {
	h := stmtHost(t, stmtIntFn(sumSource, stmtIntT))
	x := parseExpr(t, "Sum(32) +\nSum(32)")
	fn := h.funcs["Sum"]
	fn.Const = false
	v, full := evalOne(t, h, Config{}, x)
	mustInt(t, v, 32*31, "sum twice")
	second := syntax.StartPos(x.(*syntax.Operation).Y)
	for _, limit := range []int{full.Steps / 2, full.Steps/2 + 1, full.Steps/2 + 2, full.Steps - 1, full.Steps} {
		cfg := Config{MaxSteps: limit}
		fn.Const = false
		_, want, wantErr := Eval(h, cfg, x)
		fn.Const = true
		got, stats, err := Eval(h, cfg, x)
		if stats != want {
			t.Fatalf("limit %d: charged %d steps, want %d", limit, stats.Steps, want.Steps)
		}
		if limit == full.Steps {
			if err != nil || got.Int64() != 32*31 {
				t.Fatalf("exact budget: got %v, %v", got, err)
			}
			continue
		}
		failure, ok := err.(*Error)
		if !ok || failure.Code != CodeStepLimit || *failure != *wantErr.(*Error) {
			t.Fatalf("limit %d: got %#v, want %#v", limit, err, wantErr)
		}
		if limit <= full.Steps/2+1 && failure.Pos != second {
			t.Fatalf("limit %d: failed at %v, want second call at %v", limit, failure.Pos, second)
		}
	}
}

func TestCallReuseIncludesCallerStorage(t *testing.T) {
	h := stmtHost(t, stmtIntFn(sumSource, stmtIntT), stmtIntFn(`package p
func Caller() int {
	a := Sum(32)
	pad := "`+strings.Repeat("x", 4080)+`"
	_ = pad
	return a + Sum(32) + Sum(32)
}`))
	x := parseExpr(t, "Caller()")
	for _, size := range []int64{4096, 8192} {
		cfg := Config{MaxValueBytes: size, WordSize: 8}
		h.funcs["Sum"].Const = false
		_, want, wantErr := Eval(h, cfg, x)
		h.funcs["Sum"].Const = true
		got, stats, err := Eval(h, cfg, x)
		if stats != want {
			t.Fatalf("%d bytes: charged %d steps, want %d", size, stats.Steps, want.Steps)
		}
		if size == 4096 {
			failure, ok := err.(*Error)
			if !ok || failure.Code != CodeTooLarge || *failure != *wantErr.(*Error) {
				t.Fatalf("caller + locals: got %#v, want %#v", err, wantErr)
			}
		} else if err != nil || got.Int64() != 3*32*31/2 {
			t.Fatalf("large budget: got %v, %v", got, err)
		}
	}
}

type changingCallHost struct {
	*fakeHost
	bindings map[string][]Entity
}

func (h *changingCallHost) Resolve(id *syntax.Name) Entity {
	if seq := h.bindings[id.Value]; len(seq) > 0 {
		h.bindings[id.Value] = seq[1:]
		return seq[0]
	}
	return h.fakeHost.Resolve(id)
}

func TestCallReuseResolvesInputsInOrder(t *testing.T) {
	base := stmtHost(t,
		stmtIntFn("package p\nfunc Pair(x, y int) int { for range 32 {}; return 10*x+y }", stmtIntT, stmtIntT),
		stmtIntFn("package p\nfunc Read() int { for range 32 {}; return V }"))
	h := &changingCallHost{fakeHost: base, bindings: make(map[string][]Entity)}
	for _, n := range []int64{1, 2, 1, 2, 3, 4} {
		h.bindings["V"] = append(h.bindings["V"], Entity{Kind: EntConst, Const: IntValue(big.NewInt(n), stmtIntT)})
	}
	x := parseExpr(t, "Pair(V,V) + Pair(V,V) + Read() + Read()")
	got, _, err := Eval(h, Config{}, x)
	if err != nil || got.Int64() != 12+12+3+4 {
		t.Fatalf("changed argument order or reused a host read: %v, %v", got, err)
	}
}

func TestCallReuseDistinguishesDefinitionsAndTypes(t *testing.T) {
	narrow := parseFunc(t, "package p\nfunc F(x int8) int { for range 32 {}; x++; return x }", true, []*Type{BasicType("int8")}, []*Type{stmtIntT})
	wide := *narrow
	wide.Params = []Param{{Decl: narrow.Params[0].Decl, Type: BasicType("int16")}}
	other := parseFunc(t, "package p\nfunc F(x int16) int { for range 32 {}; return x+3 }", true, []*Type{BasicType("int16")}, []*Type{stmtIntT})
	h := &changingCallHost{fakeHost: newFakeHost(t), bindings: map[string][]Entity{
		"F": {{Kind: EntConstFunc, Fn: narrow}, {Kind: EntConstFunc, Fn: &wide}, {Kind: EntConstFunc, Fn: other}},
	}}
	got, _, err := Eval(h, Config{}, parseExpr(t, "F(127) + F(127) + F(127)"))
	if err != nil || got.Int64() != -128+128+130 {
		t.Fatalf("same name, different signatures and bodies: %v, %v", got, err)
	}
}

func TestCallReuseIsLocalToEval(t *testing.T) {
	h := stmtHost(t, stmtIntFn("package p\nfunc Inc(x int) int { for range 32 {}; return x+1 }", stmtIntT))
	cmp := parseExpr(t, "Inc(2147483647) < 0")
	sum := parseExpr(t, "Inc(2147483647)/4 + Inc(2147483647)/4")
	for _, word := range []int64{8, 4} {
		v, stats := evalOne(t, h, Config{WordSize: word}, cmp)
		if v.Bool() != (word == 4) {
			t.Fatalf("word size %d: cmp = %v, want %v", word, v.Bool(), word == 4)
		}
		if err := evalErr(t, h, Config{WordSize: word, MaxSteps: stats.Steps - 1}, cmp); err.Code != CodeStepLimit {
			t.Fatalf("word size %d, lower budget cmp: %v", word, err)
		}
		v, stats = evalOne(t, h, Config{WordSize: word}, sum)
		want := int64(1 << 30)
		if word == 4 {
			want = -1 << 30
		}
		mustInt(t, v, want, "target-width addition")
		if err := evalErr(t, h, Config{WordSize: word, MaxSteps: stats.Steps - 1}, sum); err.Code != CodeStepLimit {
			t.Fatalf("word size %d, lower budget sum: %v", word, err)
		}
	}
}

func TestCallReusePreservesScalarBitsAndConstness(t *testing.T) {
	u := BasicType("uint64")
	h := stmtHost(t,
		stmtIntFn("package p\nfunc I(x int) int { for range 32 {}; return x }", stmtIntT),
		stmtBoolFn("package p\nfunc Not(x bool) bool { for range 32 {}; return !x }", stmtBoolT),
		stmtFunc{src: "package p\nfunc U(x uint64) uint64 { for range 32 {}; return x }", params: []*Type{u}, results: []*Type{u}},
		stmtFunc{src: "package p\nfunc Max() int8 { for range 32 {}; return 127 }", results: []*Type{BasicType("int8")}})
	for _, src := range []string{
		"I(-7) + I(7) == 0",
		"I(-7) + I(-7) == -14",
		"Not(false) && Not(false) && !Not(true)",
		"U(18446744073709551615) == U(18446744073709551615)",
	} {
		v, _ := evalOne(t, h, Config{}, parseExpr(t, src))
		if !v.Bool() {
			t.Fatalf("scalar round trip: %s", src)
		}
	}
	if err := evalErr(t, h, Config{}, parseExpr(t, "Max() + Max()")); err.Code != CodeEval {
		t.Fatalf("typed constant addition must overflow: %v", err)
	}
}

func TestCallReuseKeepsResultsIndependent(t *testing.T) {
	slice := &Type{Kind: KSlice, Elem: stmtIntT}
	h := stmtHost(t,
		stmtFunc{src: "package p\nfunc Fresh() []int { for range 32 {}; return []int{7} }", results: []*Type{slice}},
		stmtIntFn("package p\nfunc Check(a, b []int) int { a[0]++; return b[0] }", slice, slice),
		stmtIntFn("package p\nfunc Tick(s []int) int { for range 32 {}; s[0]++; return s[0] }", slice),
		stmtIntFn("package p\nfunc Twice() int { s := []int{1}; return Tick(s)*10 + Tick(s) }"),
		stmtIntFn("package p\nfunc Quot(x int) int { for range 32 {}; return 42/x }", stmtIntT))
	v, _ := evalOne(t, h, Config{}, parseExpr(t, "Check(Fresh(), Fresh())"))
	mustInt(t, v, 7, "fresh backing storage")
	v, _ = evalOne(t, h, Config{}, parseExpr(t, "Twice()"))
	mustInt(t, v, 23, "repeated mutations in source order")
	if err := evalErr(t, h, Config{}, parseExpr(t, "Quot(1) + Quot(0)")); err.Code != CodeEval {
		t.Fatalf("different argument must still fail: %v", err)
	}
}

func TestCallReuseReducesRepeatedScalarWork(t *testing.T) {
	h := stmtHost(t, stmtIntFn(sumSource, stmtIntT))
	x := parseExpr(t, "Sum(64) + Sum(0x40) + Sum(8*8) + Sum(6_4)")
	run := func() {
		v, _, err := Eval(h, Config{}, x)
		if err != nil || v.Int64() != 4*64*63/2 {
			t.Fatalf("equivalent inputs: %v, %v", v, err)
		}
	}
	h.funcs["Sum"].Const = false
	plain := testing.AllocsPerRun(3, run)
	h.funcs["Sum"].Const = true
	reused := testing.AllocsPerRun(3, run)
	if reused*2 >= plain {
		t.Fatalf("four equal calls: %.0f allocations with reuse vs %.0f without", reused, plain)
	}
}

func BenchmarkCallReuse(b *testing.B) {
	src := sumSource + "\nvar _ = " + strings.Repeat("Sum(128) + ", 7) + "Sum(128)"
	file, err := syntax.Parse(syntax.NewFileBase("sum.go"), strings.NewReader(src), nil, nil, 0)
	if err != nil {
		b.Fatal(err)
	}
	decl := file.DeclList[0].(*syntax.FuncDecl)
	x := file.DeclList[1].(*syntax.VarDecl).Values
	fn := &Func{Name: "Sum", Body: decl.Body, Params: []Param{{Decl: decl.Type.ParamList[0].Name, Type: stmtIntT}}, Results: []*Type{stmtIntT}}
	h := &fakeHost{funcs: map[string]*Func{"Sum": fn}}
	for _, mode := range []string{"plain", "reuse"} {
		b.Run(mode, func(b *testing.B) {
			fn.Const = mode == "reuse"
			b.ReportAllocs()
			var stats Stats
			for b.Loop() {
				var v Value
				v, stats, err = Eval(h, Config{}, x)
				if err != nil || v.Int64() != 8*128*127/2 {
					b.Fatalf("sum: %v, %v", v, err)
				}
			}
			b.ReportMetric(float64(stats.Steps), "steps/op")
		})
	}
}

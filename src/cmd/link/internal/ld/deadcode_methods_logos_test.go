// Copyright 2020 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"bytes"
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeadcodeMethodsIterator(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveExec(t)
	t.Parallel()

	t.Run("fixed-lookup-size", func(t *testing.T) {
		for _, mode := range []string{"default", "noinline"} {
			t.Run(mode, func(t *testing.T) {
				dir := t.TempDir()
				for _, file := range []string{"deadcode_size.go", "deadcode_size_const.go"} {
					src, err := os.ReadFile(filepath.Join("testdata", "deadcode", file))
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, file), src, 0666); err != nil {
						t.Fatal(err)
					}
				}
				fixture := writeReflectionPayloads(t, dir, 128<<10)
				if mode == "noinline" {
					fixture.gcflags = "-l"
				}
				v := reflectionLookup{"const", []string{"Alpha", "Beta"}}
				fixture.checkSymbols(t, v)
				fixture.strippedSize(t, v)
			})
		}
	})

	const common = `package main

import (
	"iter"
	"reflect"
)

type T int
type V struct{ reflect.Value }

var target any = T(41)
var calls int

//go:noinline
func (t T) M() {
	if t != 41 { panic("wrong receiver") }
	calls++
}

func invokeType(seq iter.Seq[reflect.Method]) {
	for m := range seq {
		if m.Index != 0 || m.Name != "M" { panic("wrong Type method") }
		m.Func.Call([]reflect.Value{reflect.ValueOf(target)})
	}
}

func invokeValue(m reflect.Method, f reflect.Value) bool {
	if m.Index != 0 || m.Name != "M" { panic("wrong Value method") }
	f.Call(nil)
	return true
}

func invokeMethod(m reflect.Method) bool {
	if m.Index != 0 || m.Name != "M" { panic("wrong Type method") }
	m.Func.Interface().(func(T))(T(41))
	return true
}

func main() {
	if reflect.TypeOf(target).NumMethod() != 1 { panic("wrong method count") }
	want := test()
	if calls != want { panic("wrong T.M call count") }
	println("ok")
}
`

	tests := []struct {
		name, program string
	}{
		{"direct-type-method", `
func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target)).MethodByName("Method")
	out := v.Call([]reflect.Value{reflect.ValueOf(0)})
	invokeMethod(out[0].Interface().(reflect.Method))
	return 1
}`},
		{"helper-type-method", `
//go:noinline
func lookup(v reflect.Value) reflect.Value {
	return v.MethodByName("Method")
}

func test() int {
	v := lookup(reflect.ValueOf(reflect.TypeOf(target)))
	out := v.Call([]reflect.Value{reflect.ValueOf(0)})
	invokeMethod(out[0].Interface().(reflect.Method))
	return 1
}`},
		{"direct-type-method-by-name", `
func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target)).MethodByName("MethodByName")
	out := v.Call([]reflect.Value{reflect.ValueOf("M")})
	if !out[1].Bool() { panic("missing method") }
	invokeMethod(out[0].Interface().(reflect.Method))
	return 1
}`},
		{"helper-type-method-by-name", `
//go:noinline
func lookup(v reflect.Value) reflect.Value {
	return v.MethodByName("MethodByName")
}

func test() int {
	v := lookup(reflect.ValueOf(reflect.TypeOf(target)))
	out := v.Call([]reflect.Value{reflect.ValueOf("M")})
	if !out[1].Bool() { panic("missing method") }
	invokeMethod(out[0].Interface().(reflect.Method))
	return 1
}`},
		{"direct-value-method", `
func test() int {
	v := reflect.ValueOf(reflect.ValueOf(target)).MethodByName("Method")
	out := v.Call([]reflect.Value{reflect.ValueOf(0)})
	out[0].Interface().(reflect.Value).Interface().(func())()
	return 1
}`},
		{"helper-value-method-by-name", `
//go:noinline
func lookup() reflect.Value {
	return reflect.ValueOf(reflect.ValueOf(target)).MethodByName("MethodByName")
}

func test() int {
	out := lookup().Call([]reflect.Value{reflect.ValueOf("M")})
	out[0].Interface().(reflect.Value).Interface().(func())()
	return 1
}`},
		{"saved-value-lookup-index", `
var lookup = reflect.Value.Method

func test() int {
	lookup(reflect.ValueOf(target), 0).Interface().(func())()
	return 1
}`},
		{"saved-value-lookup-name", `
var lookup = reflect.Value.MethodByName

func test() int {
	lookup(reflect.ValueOf(target), "M").Interface().(func())()
	return 1
}`},
		{"generic-pointer-lookup", `
//go:noinline
func invoke[P any](lookup func(P, int) reflect.Value, v P) {
	lookup(v, 0).Interface().(func())()
}

func test() int {
	v := reflect.ValueOf(target)
	invoke((*reflect.Value).Method, &v)
	return 1
}`},
		{"pointer-lookup-index", `
var lookup = (*reflect.Value).Method

func test() int {
	v := reflect.ValueOf(target)
	lookup(&v, 0).Interface().(func())()
	return 1
}`},
		{"pointer-lookup-name", `
var lookup = (*reflect.Value).MethodByName

func test() int {
	v := reflect.ValueOf(target)
	lookup(&v, "M").Interface().(func())()
	return 1
}`},
		{"pointer-lookup-reflected", `
func test() int {
	v := reflect.ValueOf(target)
	lookup := reflect.ValueOf((*reflect.Value).Method)
	out := lookup.Call([]reflect.Value{reflect.ValueOf(&v), reflect.ValueOf(0)})
	out[0].Interface().(reflect.Value).Interface().(func())()
	return 1
}`},
		{"pointer-lookup-bound-index", `
func test() int {
	v := reflect.ValueOf(target)
	lookup := (&v).Method
	lookup(0).Interface().(func())()
	return 1
}`},
		{"pointer-lookup-bound-name", `
func test() int {
	v := reflect.ValueOf(target)
	lookup := (&v).MethodByName
	lookup("M").Interface().(func())()
	return 1
}`},
		{"pointer-lookup-direct", `
func test() int {
	v := reflect.ValueOf(target)
	(*reflect.Value).Method(&v, 0).Interface().(func())()
	return 1
}`},
		{"pointer-lookup-interface-index", `
type indexer interface { Method(int) reflect.Value }

//go:noinline
func invoke(x indexer) { x.Method(0).Interface().(func())() }

func test() int {
	v := reflect.ValueOf(target)
	invoke(&v)
	return 1
}`},
		{"pointer-lookup-interface-name", `
type finder interface { MethodByName(string) reflect.Value }

//go:noinline
func invoke(x finder, name string) { x.MethodByName(name).Interface().(func())() }

func test() int {
	v := reflect.ValueOf(target)
	invoke(&v, "M")
	return 1
}`},
		{"typed-lookup-index", `
func test() int {
	v := reflect.ValueOf(target)
	lookup := reflect.ValueOf(&v).MethodByName("Method").Interface().(func(int) reflect.Value)
	lookup(0).Interface().(func())()
	return 1
}`},
		{"typed-lookup-name", `
func test() int {
	v := reflect.ValueOf(target)
	lookup := reflect.ValueOf(&v).MethodByName("MethodByName").Interface().(func(string) reflect.Value)
	lookup("M").Interface().(func())()
	return 1
}`},
		{"unrelated-lookup-names", `
type S struct{}
func (S) Method(i int) int { return i + 1 }
func (S) MethodByName(s string) string { return s + "!" }

//go:noinline
func lookup() reflect.Value {
	return reflect.ValueOf(S{}).MethodByName("MethodByName")
}

func test() int {
	v := reflect.ValueOf(S{}).MethodByName("Method")
	if v.Call([]reflect.Value{reflect.ValueOf(41)})[0].Int() != 42 { panic("wrong Method") }
	if lookup().Call([]reflect.Value{reflect.ValueOf("ok")})[0].String() != "ok!" { panic("wrong MethodByName") }
	return 0
}`},
		{"unrelated-fixed-returns", `
type S int
func (S) Alpha() int { return 12 }
func (S) Beta() int { return 34 }

//go:noinline
func lookup(v reflect.Value, beta bool) reflect.Value {
	if beta { return v.MethodByName("Beta") }
	return v.MethodByName("Alpha")
}

func test() int {
	for i, want := range []int64{12, 34} {
		v := lookup(reflect.ValueOf(S(0)), i != 0)
		if v.Call(nil)[0].Int() != want { panic("wrong lookup") }
	}
	return 0
}`},
		{"mixed-fixed-bound-seq", `
//go:noinline
func lookup(v reflect.Value, fixed bool) reflect.Value {
	if fixed { return v.MethodByName("Alpha") }
	return v.MethodByName("Seq")
}

func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target).Methods())
	seq := lookup(reflect.ValueOf(v), false).Call(nil)[0].Interface().(iter.Seq[reflect.Value])
	for m := range seq { invokeMethod(m.Interface().(reflect.Method)) }
	return 1
}`},
		{"mixed-fixed-overwritten-seq2", `
//go:noinline
func lookup(v reflect.Value, fixed bool) reflect.Value {
	if fixed { return v.MethodByName("Beta") }
	p := &v
	*p = reflect.ValueOf(reflect.ValueOf(reflect.ValueOf(target).Methods()).Seq2)
	return v
}

func test() int {
	v := lookup(reflect.ValueOf(target), false)
	seq := v.Call(nil)[0].Interface().(iter.Seq2[reflect.Value, reflect.Value])
	for _, f := range seq { f.Interface().(reflect.Value).Interface().(func())() }
	return 1
}`},
		{"unrelated", `
type S struct{}
func (S) Methods() int { return 73 }
var sink any

func test() int {
	out := reflect.ValueOf(S{}).MethodByName("Methods").Call(nil)
	if out[0].Int() != 73 { panic("wrong S.Methods result") }
	sink = V{reflect.ValueOf(target)}
	return 0
}`},
		{"unrelated-goto", `
type S struct{}
func (S) Methods() int { return 73 }
var sink any

func test() int {
	n := 0
again:
	n++
	if n < 2 {
		goto again
	}
	m := reflect.ValueOf(S{}).MethodByName("Methods")
	out := m.Call(nil)
	if out[0].Int() != 73 { panic("wrong S.Methods result") }
	sink = V{reflect.ValueOf(target)}
	return 0
}`},
		{"type", `
func test() int {
	invokeType(reflect.TypeOf(target).Methods())
	return 1
}`},
		{"value", `
func test() int {
	reflect.ValueOf(target).Methods()(invokeValue)
	return 1
}`},
		{"saved", `
var saved iter.Seq[reflect.Method]

//go:noinline
func save() { saved = reflect.TypeOf(target).Methods() }

func test() int {
	save()
	invokeType(saved)
	return 1
}`},
		{"expression", `
var saved = reflect.Value.Methods

func test() int {
	saved(reflect.ValueOf(target))(invokeValue)
	return 1
}`},
		{"bound", `
var saved func() iter.Seq2[reflect.Method, reflect.Value]

func test() int {
	saved = reflect.ValueOf(target).Methods
	saved()(invokeValue)
	return 1
}`},
		{"generic", `
//go:noinline
func invoke[X interface{ Methods() iter.Seq[reflect.Method] }](x X) {
	invokeType(x.Methods())
}

func test() int {
	invoke(reflect.TypeOf(target))
	return 1
}`},
		{"receiver", `
func test() int {
	receiver := reflect.ValueOf(target)
	seq := reflect.ValueOf(receiver).MethodByName("Methods").Call(nil)[0]
	seq.Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"reflect", `
//go:noinline
func lookup(x any) reflect.Value {
	return reflect.ValueOf(x).MethodByName("Methods")
}

func test() int {
	seq := lookup(V{reflect.ValueOf(target)}).Call(nil)[0]
	seq.Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"unrelated-embedded", `
type S struct{}
func (S) Methods() int { return 73 }
type E struct{ S }
var sink any

func test() int {
	out := reflect.ValueOf(E{}).MethodByName("Methods").Call(nil)
	if out[0].Int() != 73 { panic("wrong S.Methods result") }
	sink = V{reflect.ValueOf(target)}
	return 0
}`},
		{"unrelated-pointer", `
type P struct{}
func (*P) Methods() int { return 73 }
var sink any

func test() int {
	out := reflect.ValueOf(&P{}).MethodByName("Methods").Call(nil)
	if out[0].Int() != 73 { panic("wrong P.Methods result") }
	sink = V{reflect.ValueOf(target)}
	return 0
}`},
		{"discarded-method-value", `
func test() int {
	f := reflect.ValueOf(target).Methods
	_ = f
	return 0
}`},
		{"discarded-value", `
func test() int {
	seq := reflect.ValueOf(target).Methods()
	_ = seq
	return 0
}`},
		{"discarded-sink", `
var sink any = reflect.TypeOf(target).Methods()

func test() int {
	_ = sink
	return 0
}`},
		{"discarded-returned", `
//go:noinline
func makeSeq() iter.Seq[reflect.Method] {
	return reflect.TypeOf(target).Methods()
}

func test() int {
	seq := makeSeq()
	_ = seq
	return 0
}`},
		{"discarded-forwarder", `
type W struct{ reflect.Type }
var sink any

func test() int {
	sink = W{reflect.TypeOf(target)}
	return 0
}`},
		{"reflect-call-type", `
func test() int {
	typeSeq := reflect.ValueOf(reflect.TypeOf(target).Methods())
	typeSeq.Call([]reflect.Value{reflect.ValueOf(func(m reflect.Method) bool {
		if m.Index != 0 || m.Name != "M" { panic("wrong Type method") }
		m.Func.Call([]reflect.Value{reflect.ValueOf(target)})
		return true
	})})
	return 1
}`},
		{"reflect-call-value", `
func test() int {
	valueSeq := reflect.ValueOf(reflect.ValueOf(target).Methods())
	valueSeq.Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"reflect-call-direct", `
func test() int {
	reflect.ValueOf(reflect.ValueOf(target).Methods()).Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"goto-forward", `
//go:noinline
func invoke(seq any, skip bool) {
	if skip {
		goto call
	}
	seq = func(func(reflect.Method, reflect.Value) bool) { panic("assignment not skipped") }
call:
	reflect.ValueOf(seq).Call([]reflect.Value{reflect.ValueOf(invokeValue)})
}

func test() int {
	invoke(reflect.ValueOf(target).Methods(), true)
	return 1
}`},
		{"goto-backward", `
func test() int {
	first := true
	again := true
	seq := reflect.ValueOf(func(func(reflect.Method, reflect.Value) bool) { first = false })
call:
	seq.Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	if first { panic("first call skipped") }
	if again {
		again = false
		seq = reflect.ValueOf(reflect.ValueOf(target).Methods())
		goto call
	}
	return 1
}`},
		{"saved-method", `
func test() int {
	f := reflect.ValueOf(target).Method
	f(0).Call(nil)
	return 1
}`},
		{"saved-methodbyname", `
func test() int {
	f := reflect.ValueOf(target).MethodByName
	f("M").Call(nil)
	return 1
}`},
		{"saved-methodbyname-var", `
func test() int {
	name := "M"
	f := reflect.ValueOf(target).MethodByName
	f(name).Call(nil)
	return 1
}`},
		{"embedded-method", `
func test() int {
	out := reflect.ValueOf(V{reflect.ValueOf(target)}).MethodByName("Method").Call([]reflect.Value{reflect.ValueOf(0)})
	out[0].Interface().(reflect.Value).Call(nil)
	return 1
}`},
		{"pointer-write", `
//go:noinline
func replace(p *any) { *p = reflect.ValueOf(target).Methods() }

func test() int {
	var x any = func() {}
	replace(&x)
	reflect.ValueOf(x).Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"captured-write", `
func test() int {
	var x any = func() {}
	set := func() { x = reflect.ValueOf(target).Methods() }
	set()
	reflect.ValueOf(x).Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"interface-dynamic", `
type Iter func(func(reflect.Method, reflect.Value) bool)
func (Iter) String() string { return "methods" }
type stringer interface{ String() string }

func test() int {
	var s stringer = Iter(reflect.ValueOf(target).Methods())
	reflect.ValueOf(s).Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"package-call", `
var call = reflect.Value.Call

func test() int {
	call(reflect.ValueOf(reflect.ValueOf(target).Methods()), []reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"package-bound-call", `
var call func([]reflect.Value) []reflect.Value

func test() int {
	call = reflect.ValueOf(reflect.ValueOf(target).Methods()).Call
	call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"interface-call", `
type caller interface{ Call([]reflect.Value) []reflect.Value }
var saved caller

func test() int {
	saved = reflect.ValueOf(reflect.ValueOf(target).Methods())
	saved.Call([]reflect.Value{reflect.ValueOf(invokeValue)})
	return 1
}`},
		{"reflect-call-call", `
func test() int {
	seq := reflect.ValueOf(reflect.ValueOf(target).Methods())
	args := reflect.ValueOf([]reflect.Value{reflect.ValueOf(invokeValue)})
	reflect.ValueOf(reflect.Value.Call).Call([]reflect.Value{reflect.ValueOf(seq), args})
	return 1
}`},
		{"seq", `
func test() int {
	for m := range reflect.ValueOf(reflect.TypeOf(target).Methods()).Seq() {
		invokeMethod(m.Interface().(reflect.Method))
	}
	return 1
}`},
		{"seq2", `
func test() int {
	for m, f := range reflect.ValueOf(reflect.ValueOf(target).Methods()).Seq2() {
		invokeValue(m.Interface().(reflect.Method), f.Interface().(reflect.Value))
	}
	return 1
}`},
		{"package-seq2", `
var seq2 = reflect.Value.Seq2

func test() int {
	for m, f := range seq2(reflect.ValueOf(reflect.ValueOf(target).Methods())) {
		invokeValue(m.Interface().(reflect.Method), f.Interface().(reflect.Value))
	}
	return 1
}`},
		{"interface-seq", `
type sequencer interface{ Seq() iter.Seq[reflect.Value] }
var saved sequencer

func test() int {
	saved = reflect.ValueOf(reflect.TypeOf(target).Methods())
	for m := range saved.Seq() {
		invokeMethod(m.Interface().(reflect.Method))
	}
	return 1
}`},
		{"generic-iterator", `
//go:noinline
func each[E any](seq iter.Seq[E], f func(E) bool) {
	for e := range seq {
		if !f(e) { return }
	}
}

func test() int {
	each(reflect.TypeOf(target).Methods(), invokeMethod)
	return 1
}`},
		{"generic-iterator2", `
//go:noinline
func each2[K, V any](seq iter.Seq2[K, V], f func(K, V) bool) {
	for k, v := range seq {
		if !f(k, v) { return }
	}
}

func test() int {
	each2(reflect.ValueOf(target).Methods(), invokeValue)
	return 1
}`},
		{"unrelated-seq", `
type S struct{}
func (S) Methods() int { return 73 }
var sink any

func test() int {
	n := 0
	for range reflect.ValueOf([]int{1, 2}).Seq() {
		n++
	}
	out := reflect.ValueOf(S{}).MethodByName("Methods").Call(nil)
	if n != 2 || out[0].Int() != 73 { panic("wrong S.Methods result") }
	sink = V{reflect.ValueOf(target)}
	return 0
}`},
		{"unrelated-call", `
type S struct{}
func (S) Methods() int { return 73 }
var sink any

func test() int {
	var x any = func() int { return 73 }
	out := reflect.ValueOf(x).Call([]reflect.Value{})
	if out[0].Int() != 73 { panic("wrong func result") }
	if reflect.ValueOf(S{}).MethodByName("Methods").Call(nil)[0].Int() != 73 { panic("wrong S.Methods result") }
	sink = V{reflect.ValueOf(target)}
	return 0
}`},
		{"range-value", `
func test() int {
	var x any = func() {}
	for _, x = range []any{reflect.TypeOf(target).Methods()} {
		reflect.ValueOf(x).Call([]reflect.Value{reflect.ValueOf(invokeMethod)})
	}
	return 1
}`},
		{"range-key", `
func test() int {
	v := reflect.ValueOf(func() {})
	for v = range map[reflect.Value]bool{reflect.ValueOf(reflect.TypeOf(target).Methods()): true} {
		v.Call([]reflect.Value{reflect.ValueOf(invokeMethod)})
	}
	return 1
}`},
		{"bound-call", `
func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target).Methods())
	call := reflect.ValueOf(v).MethodByName("Call")
	args := []reflect.Value{reflect.ValueOf(invokeMethod)}
	call.Call([]reflect.Value{reflect.ValueOf(args)})
	return 1
}`},
		{"indexed-call", `
func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target).Methods())
	m, ok := reflect.TypeOf(v).MethodByName("Call")
	if !ok { panic("missing Call") }
	call := reflect.ValueOf(v).Method(m.Index)
	args := []reflect.Value{reflect.ValueOf(invokeMethod)}
	call.Call([]reflect.Value{reflect.ValueOf(args)})
	return 1
}`},
		{"bound-seq", `
func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target).Methods())
	seq := reflect.ValueOf(v).MethodByName("Seq").Call(nil)[0]
	for m := range seq.Interface().(iter.Seq[reflect.Value]) {
		invokeMethod(m.Interface().(reflect.Method))
	}
	return 1
}`},
		{"bound-seq2", `
func test() int {
	v := reflect.ValueOf(reflect.ValueOf(target).Methods())
	seq := reflect.ValueOf(v).MethodByName("Seq2").Call(nil)[0]
	for m, f := range seq.Interface().(iter.Seq2[reflect.Value, reflect.Value]) {
		if m.Interface().(reflect.Method).Name != "M" { panic("wrong method") }
		f.Interface().(reflect.Value).Interface().(func())()
	}
	return 1
}`},
		{"pointer-call", `
var call = (*reflect.Value).Call

func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target).Methods())
	call(&v, []reflect.Value{reflect.ValueOf(invokeMethod)})
	return 1
}`},
		{"pointer-seq", `
var seq = (*reflect.Value).Seq

func test() int {
	v := reflect.ValueOf(reflect.TypeOf(target).Methods())
	for m := range seq(&v) {
		invokeMethod(m.Interface().(reflect.Method))
	}
	return 1
}`},
		{"pointer-seq2", `
var seq = (*reflect.Value).Seq2

func test() int {
	v := reflect.ValueOf(reflect.ValueOf(target).Methods())
	for m, f := range seq(&v) {
		if m.Interface().(reflect.Method).Name != "M" { panic("wrong method") }
		f.Interface().(reflect.Value).Interface().(func())()
	}
	return 1
}`},
		{"direct-embedded-tail-call", `
type Caller interface{ Call([]reflect.Value) []reflect.Value }
type W struct{ Caller }

func test() int {
	w := W{reflect.ValueOf(reflect.TypeOf(target).Methods())}
	(*W).Call(&w, []reflect.Value{reflect.ValueOf(invokeMethod)})
	return 1
}`},
		{"embedded-tail-call", `
type Caller interface{ Call([]reflect.Value) []reflect.Value }
type W struct{ Caller }
var invoke = (*W).Call

func test() int {
	w := W{reflect.ValueOf(reflect.TypeOf(target).Methods())}
	invoke(&w, []reflect.Value{reflect.ValueOf(invokeMethod)})
	return 1
}`},
		{"user-methods-wrapper", `
type S struct{}
func (S) Methods(seq iter.Seq[reflect.Method], yield func(reflect.Method) bool) { seq(yield) }
var consume = (*S).Methods

func test() int {
	consume(&S{}, reflect.TypeOf(target).Methods(), invokeMethod)
	return 1
}`},
		{"unrelated-invoker-name", `
type S struct{}
func (S) Call(i int) int { return i + 1 }

func test() int {
	out := reflect.ValueOf(S{}).MethodByName("Call").Call([]reflect.Value{reflect.ValueOf(72)})
	if out[0].Int() != 73 { panic("wrong Call result") }
	return 0
}`},
		{"saved-overwritten", `
func test() int {
	var x any = reflect.TypeOf(target).Methods()
	v := reflect.ValueOf(x)
	x = func() {}
	v.Call([]reflect.Value{reflect.ValueOf(invokeMethod)})
	if _, ok := x.(func()); !ok { panic("x not overwritten") }
	return 1
}`},
		{"saved-interface-overwritten", `
func test() int {
	var x any = reflect.ValueOf(target).Methods()
	y := x
	x = func() {}
	v := reflect.ValueOf(y)
	y = 42
	v.Call([]reflect.Value{reflect.ValueOf(func(m reflect.Method, f reflect.Value) bool {
		if m.Name != "M" { panic("wrong method") }
		f.Interface().(func())()
		return true
	})})
	if _, ok := x.(func()); !ok || y != 42 { panic("sources not overwritten") }
	return 1
}`},
		{"saved-copy-overwritten", `
func test() int {
	var x any = reflect.TypeOf(target).Methods()
	v := reflect.ValueOf(x)
	w := v
	x = func() {}
	v = reflect.ValueOf(x)
	w.Call([]reflect.Value{reflect.ValueOf(invokeMethod)})
	if _, ok := x.(func()); !ok || v.Kind() != reflect.Func { panic("x not overwritten") }
	return 1
}`},
		{"unrelated-overwritten", `
func test() int {
	var x any = func() int { return 73 }
	v := reflect.ValueOf(x)
	x = reflect.TypeOf(target).Methods()
	out := v.Call([]reflect.Value{})
	if out[0].Int() != 73 { panic("wrong func result") }
	if _, ok := x.(iter.Seq[reflect.Method]); !ok { panic("x not overwritten") }
	return 0
}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			src := filepath.Join(dir, "main.go")
			if err := os.WriteFile(src, []byte(common+test.program), 0666); err != nil {
				t.Fatal(err)
			}
			t.Run("default", func(t *testing.T) {
				runMethodsIterator(t, src, test.name)
			})
			t.Run("noinline", func(t *testing.T) {
				runMethodsIterator(t, src, test.name, "-gcflags=-l")
			})
		})
	}
}

func runMethodsIterator(t *testing.T, src, name string, flags ...string) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "methods.exe")
	args := []string{"build", "-ldflags=-dumpdep", "-o", exe}
	args = append(args, flags...)
	cmd := testenv.Command(t, testenv.GoToolPath(t), append(args, src)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %v:\n%s", cmd.Args, err, out)
	}
	want := !strings.HasPrefix(name, "unrelated") && !strings.HasPrefix(name, "discarded")
	if bytes.Contains(out, []byte("main.T.M\n")) != want {
		t.Errorf("main.T.M reachable: want %v", want)
	}
	if (name == "unrelated" || name == "unrelated-embedded" || name == "unrelated-seq" || name == "unrelated-call") && !bytes.Contains(out, []byte("main.S.Methods\n")) {
		t.Error("main.S.Methods should be reachable")
	}
	if name == "unrelated-pointer" && !bytes.Contains(out, []byte("main.(*P).Methods\n")) {
		t.Error("main.(*P).Methods should be reachable")
	}
	if out, err := testenv.Command(t, exe).CombinedOutput(); err != nil || string(out) != "ok\n" {
		t.Fatalf("%s: %v: %q", exe, err, out)
	}
}

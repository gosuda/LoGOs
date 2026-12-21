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

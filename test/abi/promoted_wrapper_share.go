// run

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

type S int

func (s *S) Add(n int) int {
	*s += S(n)
	return int(*s)
}

func (s S) Get() int { return int(s) }

func (s *S) Self() *S { return s }

type adder interface {
	Add(int) int
}

type getter interface {
	Get() int
}

type Pad struct{ x int64 }

type T0 struct{ S }

type T1 struct {
	Pad
	S
}

type Flat struct {
	pad [16]byte
	S
}

type Nested struct {
	Pad
	T1
}

type TP struct{ *S }

type valGetter struct{ v int }

func (x valGetter) First() int { return -1 }
func (x valGetter) Get() int   { return x.v }

type pair interface {
	First() int
	getter
}

type withIface struct{ pair }

//go:noinline
func get(g getter) int { return g.Get() }

//go:noinline
func self(x interface{ Self() *S }) *S { return x.Self() }

//go:noinline
func call[I adder](x I, n int) int {
	return x.Add(n)
}

func mustPanic(name string, f func()) {
	defer func() {
		if recover() == nil {
			panic(name + ": want panic")
		}
	}()
	f()
}

func main() {
	t0 := &T0{S: 1}
	var a adder = t0
	if got := a.Add(2); got != 3 || t0.S != 3 {
		panic("offset zero interface dispatch")
	}

	t1 := &T1{Pad{9}, 10}
	if got := (*T1).Add(t1, 5); got != 15 || t1.S != 15 {
		panic("offset non-zero method expression")
	}
	a = t1
	if got := a.Add(1); got != 16 {
		panic("offset non-zero interface dispatch")
	}
	if got := get(t1); got != 16 {
		panic("value receiver through pointer outer")
	}
	savedGet := t1.Get
	if got := reflect.ValueOf(t1).MethodByName("Add").Call([]reflect.Value{reflect.ValueOf(4)})[0].Int(); got != 20 || t1.S != 20 {
		panic("reflect method value call")
	}
	m, ok := reflect.TypeOf(t1).MethodByName("Get")
	if !ok || m.Func.Call([]reflect.Value{reflect.ValueOf(t1)})[0].Int() != 20 {
		panic("reflect method expression call")
	}
	if n := reflect.TypeOf(T1{}).NumMethod(); n != 1 {
		panic("value method set includes pointer method")
	}
	if n := reflect.TypeOf(t1).NumMethod(); n != 3 {
		panic("pointer method set size")
	}

	if got := call(t1, 1); got != 21 {
		panic("generic dictionary call through shared wrapper")
	}
	if got := call(t0, 4); got != 7 {
		panic("generic dictionary call at offset zero")
	}
	if savedGet() != 16 || T1.Get(*t1) != 21 {
		panic("bound value receiver did not retain its copy")
	}

	flat := &Flat{S: 30}
	nested := &Nested{Pad{1}, T1{Pad{2}, 40}}
	if self(flat) != &flat.S || self(nested) != &nested.S {
		panic("wrong cumulative receiver adjustment")
	}
	if call(flat, 3) != 33 || call(nested, 4) != 44 {
		panic("generic dictionaries for equivalent promoted methods")
	}
	fm, ok := reflect.TypeOf(flat).MethodByName("Add")
	if !ok || fm.Type != reflect.TypeFor[func(*Flat, int) int]() {
		panic("wrong reflected Flat.Add signature")
	}
	nm, ok := reflect.TypeOf(nested).MethodByName("Add")
	if !ok || nm.Type != reflect.TypeFor[func(*Nested, int) int]() {
		panic("wrong reflected Nested.Add signature")
	}
	if fm.Func.Interface().(func(*Flat, int) int)(flat, 5) != 38 ||
		nm.Func.Interface().(func(*Nested, int) int)(nested, 6) != 50 ||
		flat.S != 38 || nested.S != 50 {
		panic("reflected promoted method expressions")
	}

	s := S(3)
	tp := TP{S: &s}
	a = &tp
	if got := a.Add(1); got != 4 || s != 4 {
		panic("embedded pointer path")
	}
	savedAdd := tp.Add
	tp.S = nil
	if self(&tp) != nil || savedAdd(2) != 6 || s != 6 {
		panic("bound method did not retain the embedded pointer")
	}

	if got := get(&withIface{valGetter{7}}); got != 7 {
		panic("embedded interface promoted method")
	}

	var nilT0 *T0
	var nilT1 *T1
	mustPanic("nil offset zero", func() { self(nilT0) })
	mustPanic("nil offset non-zero", func() { self(nilT1) })
	mustPanic("nil method expression", func() { (*T1).Get(nilT1) })
	mustPanic("nil reflect call", func() {
		reflect.ValueOf(nilT1).MethodByName("Add").Call([]reflect.Value{reflect.ValueOf(1)})
	})
}

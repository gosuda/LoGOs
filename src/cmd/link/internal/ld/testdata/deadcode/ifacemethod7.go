// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"reflect"
)

type S int

//go:noinline
func (s S) M() int { return int(s) + 1 }

//go:noinline
func (s S) N() int { return int(s) + 2 }

func main() {
	s := S(3)
	v := reflect.ValueOf(s)
	pv := reflect.ValueOf(&s)
	name := "M"
	copied := name

	check(v.MethodByName(name).Call(nil))
	check(v.MethodByName(copied).Call(nil))
	m, ok := v.Type().MethodByName(name)
	if !ok {
		panic("local lookup lost M")
	}
	check(m.Func.Call([]reflect.Value{v}))
	m, ok = v.Type().MethodByName(copied)
	if !ok {
		panic("copied lookup lost M")
	}
	check(m.Func.Call([]reflect.Value{v}))
	m, ok = reflect.PointerTo(v.Type()).MethodByName(name)
	if !ok {
		panic("pointer lookup lost M")
	}
	check(m.Func.Call([]reflect.Value{pv}))
	m, ok = reflect.TypeFor[S]().MethodByName(name)
	if !ok {
		panic("TypeFor lookup lost M")
	}
	check(m.Func.Call([]reflect.Value{v}))
	fmt.Println("ok")
}

func check(out []reflect.Value) {
	if len(out) != 1 || out[0].Int() != 4 {
		panic(fmt.Sprintf("got %v, want 4", out))
	}
}

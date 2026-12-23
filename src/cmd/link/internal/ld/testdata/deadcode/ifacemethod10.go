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
func (s S) Run() int { return int(s) + 1 }

type lookupType struct{ reflect.Type }

func (t lookupType) MethodByName(name string) (reflect.Method, bool) {
	if name == "Lookup" {
		return reflect.Method{
			Name: "Lookup",
			Type: reflect.TypeOf(reflect.Value.Method),
			Func: reflect.ValueOf(reflect.Value.Method),
		}, true
	}
	return t.Type.MethodByName(name)
}

//go:noinline
func invoke(t reflect.Type) int {
	m, ok := t.MethodByName("Lookup")
	if !ok {
		panic("Lookup missing")
	}
	v := reflect.ValueOf(S(3))
	out := m.Func.Call([]reflect.Value{reflect.ValueOf(v), reflect.ValueOf(0)})
	bound, ok := out[0].Interface().(reflect.Value)
	if !ok {
		panic("lookup did not return a method value")
	}
	fn, ok := bound.Interface().(func() int)
	if !ok {
		panic("lookup did not return a bound method")
	}
	return fn()
}

func main() {
	if got := invoke(lookupType{reflect.TypeOf(S(0))}); got != 4 {
		panic(fmt.Sprintf("got %d, want 4", got))
	}
	fmt.Println("ok")
}

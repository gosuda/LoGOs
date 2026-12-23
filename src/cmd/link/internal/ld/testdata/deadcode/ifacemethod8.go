// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"os"
	"reflect"
)

type S int

//go:noinline
func (s S) M() int { return int(s) + 1 }

//go:noinline
func (s S) N() int { return int(s) + 2 }

//go:noinline
func branch(v reflect.Value) []reflect.Value {
	name := "M"
	if len(os.Args) > 1 {
		name = "N"
	}
	copied := name
	return v.MethodByName(copied).Call(nil)
}

//go:noinline
func reassigned(v reflect.Value) []reflect.Value {
	name := "M"
	name = os.Args[1]
	return v.MethodByName(name).Call(nil)
}

//go:noinline
func alias(v reflect.Value) []reflect.Value {
	name := "M"
	p := &name
	*p = os.Args[1]
	m, ok := v.Type().MethodByName(name)
	if !ok {
		panic("alias lookup lost N")
	}
	return m.Func.Call([]reflect.Value{v})
}

//go:noinline
func invoke(f func()) { f() }

//go:noinline
func captured(v reflect.Value) []reflect.Value {
	name := "M"
	invoke(func() { name = os.Args[1] })
	return v.MethodByName(name).Call(nil)
}

//go:noinline
func indexed(v reflect.Value) []reflect.Value {
	names := []string{"M", "N"}
	return v.MethodByName(names[len(os.Args)-1]).Call(nil)
}

//go:noinline
func called(v reflect.Value) []reflect.Value {
	pick := func() string { return "M" }
	if len(os.Args) > 1 {
		pick = func() string { return os.Args[1] }
	}
	return v.MethodByName(pick()).Call(nil)
}

func main() {
	v := reflect.ValueOf(S(3))
	check("branch", branch(v))
	check("reassigned", reassigned(v))
	check("alias", alias(v))
	check("captured", captured(v))
	check("indexed", indexed(v))
	check("called", called(v))
	check("Value.Method", v.Method(1).Call(nil))
	check("Type.Method", v.Type().Method(1).Func.Call([]reflect.Value{v}))
	fmt.Println("ok")
}

func check(lookup string, out []reflect.Value) {
	if len(out) != 1 || out[0].Int() != 5 {
		panic(fmt.Sprintf("%s: got %v, want 5", lookup, out))
	}
}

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

func main() {
	v := reflect.ValueOf(S(3))
	name := "M"
	var m reflect.Value
	for func() bool {
		name = os.Args[1]
		m = v.MethodByName(name)
		return true
	}() {
		check(m.Call(nil))
		break
	}
	fmt.Println("ok")
}

func check(out []reflect.Value) {
	if len(out) != 1 || out[0].Int() != 5 {
		panic(fmt.Sprintf("got %v, want 5", out))
	}
}

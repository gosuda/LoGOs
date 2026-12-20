// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"reflect"
)

type Target struct{}

func (Target) KeepLocal() int  { return 1 }
func (Target) KeepGlobal() int { return 2 }
func (Target) KeepLit() int    { return 3 }
func (Target) KeepTable() int  { return 4 }
func (Target) hidden() int     { return 5 }

type Dead struct{}

func (Dead) Unused() int { return 99 }

type holder struct {
	fn func(reflect.Value, string) reflect.Value
}

var pkgMethodByName = reflect.Value.MethodByName

var dispatchTable = []func(reflect.Value, string) reflect.Value{
	reflect.Value.MethodByName,
}

func check(v reflect.Value, want int64) {
	out := v.Call(nil)
	if len(out) != 1 || out[0].Int() != want {
		panic(fmt.Sprintf("got %v, want %d", out, want))
	}
}

func main() {
	var t Target
	v := reflect.ValueOf(t)

	check(pkgMethodByName(v, "KeepGlobal"), 2)

	h := holder{fn: reflect.Value.MethodByName}
	check(h.fn(v, "KeepLit"), 3)

	check(dispatchTable[0](v, "KeepTable"), 4)
	localFn := reflect.Value.MethodByName
	check(localFn(v, "KeepLocal"), 1)

	var d *Dead
	_ = d

	fmt.Println("ok")
}

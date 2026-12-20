// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

type Target struct{}

func (Target) KeepLocal() int   { return 1 }
func (Target) KeepGlobal() int  { return 2 }
func (Target) KeepLit() int     { return 3 }
func (Target) KeepTable() int   { return 4 }
func (Target) KeepIndexed() int { return 5 }

type Dead struct{}

func (Dead) Unused() int { return 99 }

type holder struct {
	fn func(reflect.Value, string) reflect.Value
}

var pkgMethodByName = reflect.Value.MethodByName

var dispatchTable = []func(reflect.Value, string) reflect.Value{
	reflect.Value.MethodByName,
}

func main() {
	var t Target
	v := reflect.ValueOf(t)

	localFn := reflect.Value.MethodByName
	_ = localFn(v, "KeepLocal").Call(nil)
	_ = pkgMethodByName(v, "KeepGlobal").Call(nil)

	h := holder{fn: reflect.Value.MethodByName}
	_ = h.fn(v, "KeepLit").Call(nil)
	_ = dispatchTable[0](v, "KeepTable").Call(nil)

	idxFn := reflect.Value.Method
	_ = idxFn(v, 0).Call(nil)

	var d *Dead
	_ = d
}

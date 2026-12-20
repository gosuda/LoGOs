// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

type Target struct{}

func (Target) KeepIndexed() int { println("KeepIndexed"); return 5 }

type Dead struct{}

func (Dead) Unused() int { println("Unused"); return 99 }

func main() {
	var t Target
	v := reflect.ValueOf(t)

	idxFn := reflect.Value.Method
	_ = idxFn(v, 0).Call(nil)

	var d *Dead
	_ = d
}

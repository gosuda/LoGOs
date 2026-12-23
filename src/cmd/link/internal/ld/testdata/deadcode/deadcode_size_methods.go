// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

type unrelated struct{}

func (unrelated) Methods() string { return "unrelated" }

func lookup(v reflect.Value, _ string) reflect.Value {
	if got := reflect.ValueOf(unrelated{}).MethodByName("Methods").Call(nil)[0].String(); got != "unrelated" {
		panic("wrong Methods result " + got)
	}
	return v.MethodByName("Alpha")
}

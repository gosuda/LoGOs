// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

func lookup(v reflect.Value, name string) reflect.Value {
	switch name {
	case "Alpha":
		return v.Method(0)
	case "Beta":
		return v.Method(1)
	case "Gamma":
		return v.Method(2)
	default:
		panic("unknown method " + name)
	}
}

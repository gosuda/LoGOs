// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

func lookup(v reflect.Value, _ string) reflect.Value {
	return v.MethodByName("Alpha")
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import "reflect"

type Target struct{}

func (Target) Wanted() int    { return 1 }
func (Target) Unrelated() int { return 2 }

func main() {
	var t Target
	v := reflect.ValueOf(t)
	_ = v.MethodByName("Wanted").Call(nil)
}

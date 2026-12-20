// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"reflect"
)

type Target struct{}

func (Target) Wanted() int    { return 1 }
func (Target) Unrelated() int { return 2 }

func main() {
	var t Target
	v := reflect.ValueOf(t)
	out := v.MethodByName("Wanted").Call(nil)
	if len(out) != 1 || out[0].Int() != 1 {
		panic(fmt.Sprintf("got %v, want 1", out))
	}
	fmt.Println("ok")
}

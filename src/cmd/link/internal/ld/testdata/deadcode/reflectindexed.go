// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"fmt"
	"reflect"
)

type Target struct{}

func (Target) KeepFirst() int  { return 1 }
func (Target) KeepSecond() int { return 2 }
func (Target) KeepThird() int  { return 3 }
func (Target) hidden() int     { return 4 }

var lookup = reflect.Value.Method

func main() {
	v := reflect.ValueOf(Target{})
	for i := range 3 {
		got := lookup(v, i).Call(nil)
		if len(got) != 1 || got[0].Int() != int64(i+1) {
			panic(fmt.Sprintf("method %d returned %v", i, got))
		}
	}
	fmt.Println("ok")
}

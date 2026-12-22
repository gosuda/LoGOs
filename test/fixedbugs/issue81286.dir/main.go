// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"./a"
	"./b"
)

type A struct {
	a.W
}

type B struct {
	b.W
}

type C struct {
	x int
	a.W
}

type I interface {
	M(int)
}

type J interface {
	M()
}

var x I
var y J
var z I

func init() {
	x = &A{}
	y = &B{}
	z = &C{}
}

func main() {
	x.M(81286)
	y.M()
	z.M(7)

	if a.Last != 7 {
		panic(a.Last)
	}
	if !b.Called {
		panic("b.W.M was not called")
	}
	x.M(81286)
	if a.Last != 81286 {
		panic(a.Last)
	}
	if a.Hidden(x) != 1 || b.Hidden(y) != 2 || a.Hidden(z) != 1 {
		panic("wrong promoted unexported method")
	}
	if a.Hidden(y) != 0 || b.Hidden(x) != 0 {
		panic("unexported method matched a different package")
	}
}

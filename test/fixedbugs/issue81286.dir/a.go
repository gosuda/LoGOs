// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package a

type W struct{}

var Last int

func (W) M(x int) {
	Last = x
}

func (*W) hidden() int { return 1 }

func Hidden(v any) int {
	h, ok := v.(interface{ hidden() int })
	if !ok {
		return 0
	}
	return h.hidden()
}

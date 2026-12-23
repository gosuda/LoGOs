// skip

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

//go:noinline
func addUnsigned(dst []int64, n int) {
	for i := uint(0); i < uint(n); i++ {
		dst[i] = dst[i] + 1
	}
}

func main() {
	addUnsigned(nil, 0)
}

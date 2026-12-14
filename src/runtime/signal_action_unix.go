// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license in the LICENSE file.

//go:build unix && !darwin && !aix

package runtime

// savedSigAction is the kernel's action type under the name signal_unix.go
// uses.
type savedSigAction = sigactiont

// getsigaction reads the kernel's action for i into sa.
//
//go:nosplit
//go:nowritebarrierrec
func getsigaction(i uint32, sa *savedSigAction) {
	sigaction(i, nil, sa)
}

// setsigaction installs sa as the kernel's action for i.
//
//go:nosplit
//go:nowritebarrierrec
func setsigaction(i uint32, sa *savedSigAction) {
	act := *sa
	sigaction(i, &act, nil)
}

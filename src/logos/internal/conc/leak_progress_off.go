// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !logostestprogress

package conc

// newLeakWatch returns the watch of init. Without the test-progress tag
// there is no progress file and post-schedule checks keep
// leakCheckSpacing, whatever the environment holds.
func newLeakWatch() leakWatch {
	return leakWatch{written: outsideToolchain, spacing: leakCheckSpacing, clock: systemClock{}}
}

func beginLeakProgress(progressFile) uint64 { return 0 }

func finishLeakProgress(progressFile, uint64) {}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix && !aix && !linux

package signal

import "testing"

// sigtstpReregBlocked is linux-only: only Linux is known to keep a
// process-directed SIGTSTP pending on every thread while the second
// registration runs.
func sigtstpReregBlocked(t *testing.T) {
	t.Helper()
}

func sigtstpForeignCases(t *testing.T) {
	t.Helper()
}

func sigtstpPlatformChild(mode string) bool { return false }

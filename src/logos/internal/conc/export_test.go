// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package conc

import (
	"strings"
	"time"
)

// TestLeakWatch is a leak watch for the tests of this package. The
// tests are files of the toolchain, so for this watch the test files
// are the files that the user wrote.
var TestLeakWatch = leakWatch{
	written: func(file string) bool { return strings.HasSuffix(file, "_test.go") },
	clock:   systemClock{},
}

func (w leakWatch) Report() { w.report() }

// WithProgress returns a copy of the watch that writes check progress
// to path, each line with the token run. It has an effect only in a
// build with the logostestprogress tag; the package watch keeps an
// empty path, so the tests of this package never share a progress file
// with the watch of init.
func (w leakWatch) WithProgress(path, run string) leakWatch {
	w.progress = progressFile{path: path, run: run}
	return w
}

// CheckAfterEachCollection starts the part of the watch that follows
// the collections of the program, with no spacing between checks.
func (w leakWatch) CheckAfterEachCollection() { w.checkAfterCollection(time.Now()) }

// SetUnboundedAt sets the running-children count that reports a group
// without a limit, and returns the count before the call.
func SetUnboundedAt(count int) int {
	old := unboundedAt
	unboundedAt = count
	return old
}

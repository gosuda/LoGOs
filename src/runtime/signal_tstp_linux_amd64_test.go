// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package runtime_test

import (
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
)

// The kernel resets a one-shot handler before invoking it. Calling the
// handler directly from the Go trampoline would leave it installed.
func TestSignalStopOneShot(t *testing.T) {
	const sig = syscall.SIGCONT
	c := make(chan os.Signal, 1)
	old := runtime.InstallOneShotForTest(uint32(sig))
	defer runtime.RestoreSignalForTest(uint32(sig), old)
	signal.Notify(c, sig)
	signal.Stop(c)
	if runtime.IsDefaultForTest(uint32(sig)) {
		t.Fatal("Stop discarded the one-shot action before delivery")
	}
	runtime.DeliverJobControlForTest(uint32(sig))
	if !runtime.IsDefaultForTest(uint32(sig)) {
		t.Fatal("in-flight delivery did not reset the one-shot action")
	}
}

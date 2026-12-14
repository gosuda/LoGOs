// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build unix

package runtime_test

import (
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// On AIX raise needs an M. Job-control delivery must leave the pre-needm
// trampoline before it can re-raise a signal on a foreign thread.
func TestSignalStopBeforeNeedm(t *testing.T) {
	const sig = syscall.SIGCONT
	c := make(chan os.Signal, 1)
	signal.Notify(c, sig)
	signal.Stop(c)
	if runtime.SigfwdgoJobControlForTest(uint32(sig)) {
		t.Fatal("late job-control delivery ran in the pre-needm trampoline")
	}
}

// A new Notify between queue dispatch and the fallback must still receive
// the signal, even though the old channel no longer wants it.
func TestSignalStopReNotify(t *testing.T) {
	const sig = syscall.SIGCONT
	c := make(chan os.Signal, 1)
	signal.Notify(c, sig)
	signal.Stop(c)
	signal.Notify(c, sig)
	defer signal.Stop(c)
	runtime.SignalDefaultForTest(uint32(sig))
	select {
	case got := <-c:
		if got != sig {
			t.Fatalf("got %v, want %v", got, sig)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("re-registration lost queued SIGCONT")
	}
}

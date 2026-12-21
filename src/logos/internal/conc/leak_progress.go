// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build logostestprogress

package conc

import (
	"os"
	"strconv"
	"strings"
	"sync"
)

// TestProgressEnv names a file that receives "<pid> <run> <started>
// <done>\n" before and after each leak check, and TestRunEnv gives the
// token <run>, which the harness chooses for each run so that a reader
// rejects a line that an earlier run left, even one of a process that
// had the same PID. Both are empty outside tests. When the file is
// named, post-schedule checks run on every collection so tests delayed
// past the six timed checks do not wait a minute for leakCheckSpacing.
// The hook and the spacing override compile only into a build with the
// logostestprogress tag, so an ordinary monitored binary ignores the
// variables.
const (
	TestProgressEnv = "LOGOSCONC_TESTPROGRESS"
	TestRunEnv      = "LOGOSCONC_TESTRUN"
)

var leakProgress struct {
	mu      sync.Mutex
	started uint64
	done    uint64
}

// newLeakWatch returns the watch of init. With the progress file named,
// post-schedule checks run on every collection instead of
// leakCheckSpacing apart, and the run token must be one word: a line
// with an empty token or a token with a space has another count of
// fields, which no reader accepts, so the program stops at its start
// and names the variable instead of leaving a reader to time out.
func newLeakWatch() leakWatch {
	progress := progressFile{path: os.Getenv(TestProgressEnv), run: os.Getenv(TestRunEnv)}
	spacing := leakCheckSpacing
	if progress.path != "" {
		if words := strings.Fields(progress.run); len(words) != 1 || words[0] != progress.run {
			panic("logos conc progress: " + TestProgressEnv + " is set, so " + TestRunEnv + " must be one word that names the run, not " + strconv.Quote(progress.run))
		}
		spacing = 0
	}
	return leakWatch{written: outsideToolchain, spacing: spacing, progress: progress, clock: systemClock{}}
}

// beginLeakProgress publishes that a check started and returns its
// sequence, or 0 when the watch has no progress file.
func beginLeakProgress(p progressFile) uint64 {
	if p.path == "" {
		return 0
	}
	leakProgress.mu.Lock()
	defer leakProgress.mu.Unlock()
	leakProgress.started++
	seq := leakProgress.started
	writeLeakProgress(p, seq, leakProgress.done)
	return seq
}

// finishLeakProgress publishes that the check seq completed. A failed
// publication fails the process in writeLeakProgress, so a start that
// never published can never be followed by a finish: a reader only
// ever sees consistent absolute counts.
func finishLeakProgress(p progressFile, seq uint64) {
	if seq == 0 {
		return
	}
	leakProgress.mu.Lock()
	defer leakProgress.mu.Unlock()
	if seq > leakProgress.done {
		leakProgress.done = seq
	}
	writeLeakProgress(p, leakProgress.started, leakProgress.done)
}

// writeLeakProgress publishes one "<pid> <run> <started> <done>" line.
// A failed publication fails the process: a fixture that waited on a
// stale line could otherwise accept a check that sampled before its
// child parked.
func writeLeakProgress(p progressFile, started, done uint64) {
	pid := strconv.Itoa(os.Getpid())
	tmp := p.path + ".tmp." + pid
	line := pid + " " + p.run + " " + strconv.FormatUint(started, 10) + " " + strconv.FormatUint(done, 10) + "\n"
	if err := os.WriteFile(tmp, []byte(line), 0o600); err != nil {
		panic("logos conc progress: cannot write " + tmp + ": " + err.Error())
	}
	if err := os.Rename(tmp, p.path); err != nil {
		_ = os.Remove(tmp)
		panic("logos conc progress: cannot publish " + p.path + ": " + err.Error())
	}
}

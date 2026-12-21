// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build logostestprogress

package conc_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"logos/internal/conc"
)

// TestLeakWatchProgressRecordsPIDRunAndMonotonicCounts proves that a
// watch with its own progress path stamps each check with this
// process's PID, the token of the run and strictly increasing started
// and done counts, and leaves no temporary file behind. The package
// watch keeps an empty progress path, so its reports write nothing and
// cannot race this test's file.
func TestLeakWatchProgressRecordsPIDRunAndMonotonicCounts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "progress")

	conc.TestLeakWatch.Report()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the package watch wrote %s: %v", path, err)
	}

	w := conc.TestLeakWatch.WithProgress(path, "this-run")
	readProgress := func() (pid int, started, done uint64) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.Fields(string(data))
		if len(fields) != 4 || fields[1] != "this-run" {
			t.Fatalf("progress %q, want 4 fields with the run this-run", string(data))
		}
		pid, err = strconv.Atoi(fields[0])
		if err != nil {
			t.Fatal(err)
		}
		started, err = strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		done, err = strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return pid, started, done
	}

	w.Report()
	pid1, s1, d1 := readProgress()
	if pid1 != os.Getpid() {
		t.Fatalf("pid = %d, want %d", pid1, os.Getpid())
	}
	if s1 == 0 || d1 == 0 || d1 > s1 {
		t.Fatalf("after first report: started=%d done=%d", s1, d1)
	}

	w.Report()
	pid2, s2, d2 := readProgress()
	if pid2 != os.Getpid() || s2 <= s1 || d2 <= d1 {
		t.Fatalf("after second report: pid=%d started=%d done=%d (prev %d %d)", pid2, s2, d2, s1, d1)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "progress" {
		t.Fatalf("leftover files in %s: %d entries", dir, len(entries))
	}
}

// TestLeakProgressPublishFailureFailsClosed proves a publication the
// monitor cannot write fails the process instead of letting a fixture
// wait on a stale line: with the start write failing, the barrier must
// never read that check as completed.
func TestLeakProgressPublishFailureFailsClosed(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "no-such-dir", "progress")
	defer func() {
		r := recover()
		if r == nil {
			t.Fatal("Report with an unwritable progress file did not fail")
		}
		if msg := fmt.Sprint(r); !strings.Contains(msg, "logos conc progress") {
			t.Fatalf("panic = %v, want logos conc progress", r)
		}
	}()
	conc.TestLeakWatch.WithProgress(bad, "run").Report()
}

// TestLeakProgressRenameFailureFailsClosed proves the second step of a
// publication fails closed too. The progress path is a directory that
// holds a file, so the line reaches its temporary file and the rename
// into place fails: the check must panic and leave no temporary file.
func TestLeakProgressRenameFailureFailsClosed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "progress")
	if err := os.MkdirAll(filepath.Join(path, "occupied"), 0o700); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if msg := fmt.Sprint(recover()); !strings.Contains(msg, "logos conc progress: cannot publish "+path) {
				t.Fatalf("panic = %s, want logos conc progress: cannot publish %s", msg, path)
			}
		}()
		conc.TestLeakWatch.WithProgress(path, "run").Report()
	}()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "progress" {
		t.Fatalf("%s holds %d entries after the failed publication, want only progress", dir, len(entries))
	}
}

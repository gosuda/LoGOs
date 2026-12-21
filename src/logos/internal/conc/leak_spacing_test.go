// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !logostestprogress

package conc

import (
	"os"
	"path/filepath"
	"testing"
)

// TestUntaggedWatchKeepsMinuteSpacing proves synchronously what the
// script must not prove by sleeping: without the test-progress tag the
// watch ignores LOGOSCONC_TESTPROGRESS (the constant itself compiles
// only into the tagged build) and keeps minute post-schedule spacing,
// so no timed-schedule assertion can depend on when a scan ran.
func TestUntaggedWatchKeepsMinuteSpacing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "progress")
	t.Setenv("LOGOSCONC_TESTPROGRESS", path)
	t.Setenv("LOGOSCONC_TESTRUN", "run")
	w := newLeakWatch()
	if w.spacing != leakCheckSpacing {
		t.Fatalf("spacing = %v, want %v", w.spacing, leakCheckSpacing)
	}
	if w.progress != (progressFile{}) {
		t.Fatalf("progress = %+v, want none", w.progress)
	}
	if seq := beginLeakProgress(progressFile{path: path, run: "run"}); seq != 0 {
		t.Fatalf("begin = %d, want 0", seq)
	}
	finishLeakProgress(progressFile{path: path, run: "run"}, 1)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("untagged watch wrote %s", path)
	}
}

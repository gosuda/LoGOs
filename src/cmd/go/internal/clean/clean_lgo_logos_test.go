// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package clean

import (
	"internal/logosfile"
	"testing"

	"cmd/go/internal/cfg"
)

func TestLogosMarkCleanTargets(t *testing.T) {
	saved := cfg.Logos
	t.Cleanup(func() { cfg.Logos = saved })

	cfg.Logos = false
	for _, ext := range logosfile.Exts() {
		toRemove := map[string]bool{}
		logosMarkCleanTargets("helper"+ext, toRemove)
		logosMarkCleanTargets("widget_test"+ext, toRemove)
		if len(toRemove) != 0 {
			t.Fatalf("plain go mode (ext %q): expected no LoGOs clean targets, got %v", ext, toRemove)
		}
	}

	cfg.Logos = true
	for _, ext := range logosfile.Exts() {
		toRemove := map[string]bool{}
		logosMarkCleanTargets("helper"+ext, toRemove)
		logosMarkCleanTargets("widget_test"+ext, toRemove)
		logosMarkCleanTargets("plain.txt", toRemove)

		for _, want := range []string{
			"helper",
			"helper.exe",
			"widget.test",
			"widget.test.exe",
			"widget_test",
			"widget_test.exe",
		} {
			if !toRemove[want] {
				t.Errorf("ext %q: expected %q in toRemove, got %v", ext, want, toRemove)
			}
		}
		if toRemove["plain"] || toRemove["plain.txt"] {
			t.Errorf("ext %q: unexpected plain file target in %v", ext, toRemove)
		}
	}
}

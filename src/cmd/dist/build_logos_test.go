// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBootstrapCacheBudget(t *testing.T) {
	root := t.TempDir()
	for _, tt := range []struct{ budget, want string }{
		{"", "off"},
		{"auto", "auto"},
		{"off", "off"},
		{"2GiB", "2GiB"},
		{"invalid", "invalid"}, // leave diagnostics to cmd/go
	} {
		t.Run("budget="+tt.budget, func(t *testing.T) {
			t.Setenv("GOCACHE", t.TempDir())
			t.Setenv("LOGOSCACHEBUDGET", tt.budget)
			setBootstrapCache(root)
			if got, want := os.Getenv("GOCACHE"), filepath.Join(root, "pkg", "obj", "go-build"); got != want {
				t.Fatalf("GOCACHE = %q, want %q", got, want)
			}
			if got := os.Getenv("LOGOSCACHEBUDGET"); got != tt.want {
				t.Fatalf("LOGOSCACHEBUDGET = %q, want %q", got, tt.want)
			}
		})
	}
}

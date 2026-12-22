// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCoverAbsIn(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "work")
	if got, want := coverAbsIn(dir, filepath.Join("a", "main.go")), filepath.Join(dir, "a", "main.go"); got != want {
		t.Errorf("coverAbsIn(%q, relative) = %q, want %q", dir, got, want)
	}
	if got := coverAbsIn(dir, ""); got != "" {
		t.Errorf("coverAbsIn(%q, \"\") = %q, want \"\"", dir, got)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(wd)
	if vol == "" {
		t.Skip("volume-relative paths only exist on Windows")
	}
	workDir := filepath.Join(vol, "work")
	sep := string(filepath.Separator)
	for _, name := range []string{
		sep + filepath.Join("src", "main.go"),
		sep + filepath.Join("generated", "main.go"),
		"/" + filepath.Join("backing", "first.go"),
	} {
		if got, want := coverAbsIn(workDir, name), filepath.Join(vol, name); got != want {
			t.Errorf("coverAbsIn(%q, %q) = %q, want %q", workDir, name, got, want)
		}
	}
}

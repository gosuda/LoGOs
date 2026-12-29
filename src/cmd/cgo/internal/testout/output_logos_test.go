// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package out_test

import (
	"bytes"
	"internal/testenv"
	"os"
	"path/filepath"
	"testing"
)

func TestExportHeaderCopy(t *testing.T) {
	testenv.MustHaveGoRun(t)
	testenv.MustHaveCGO(t)
	dir := t.TempDir()
	header := filepath.Join(dir, "installed.h")
	cmd := testenv.Command(t, testenv.GoToolPath(t), "tool", "cgo",
		"-objdir", dir, "-exportheader", header, "testdata/aligned.go")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cgo: %v\n%s", err, out)
	}

	want, err := os.ReadFile(filepath.Join(dir, "_cgo_export.h"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(header)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(got, []byte("MixedTypes(")) || !bytes.Equal(got, want) {
		t.Fatal("copied export header is incomplete")
	}
}

func TestGeneratedFileWriteError(t *testing.T) {
	testenv.MustHaveGoRun(t)
	testenv.MustHaveCGO(t)
	testenv.MustHaveSymlink(t)
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skip("requires /dev/full")
	}

	dir := t.TempDir()
	// _cgo_main.c is small enough that the write can fail only at flush.
	if err := os.Symlink("/dev/full", filepath.Join(dir, "_cgo_main.c")); err != nil {
		t.Fatal(err)
	}
	cmd := testenv.Command(t, testenv.GoToolPath(t), "tool", "cgo",
		"-objdir", dir, "testdata/aligned.go")
	if out, err := cmd.CombinedOutput(); err == nil || !bytes.Contains(out, []byte("_cgo_main.c")) {
		t.Fatalf("expected a write error for _cgo_main.c, got %v\n%s", err, out)
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const snapshotOriginal = "package a\n"

func newSnapshotAction(t *testing.T, extra ...inputFile) (*Action, inputFile) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.go")
	if err := os.WriteFile(path, []byte(snapshotOriginal), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}

	var b Builder
	hash := b.fileHash(path)
	if hash == "" {
		t.Fatalf("could not hash %s", path)
	}
	s := &inputSnapshot{files: append(extra, inputFile{path: path, hash: hash})}
	if err := s.captureFileInfo(); err != nil {
		t.Fatal(err)
	}
	return &Action{Mode: "build", inputSnapshot: s}, s.files[len(extra)]
}

func rewriteSnapshotInput(t *testing.T, input inputFile, content string) {
	t.Helper()
	if err := os.WriteFile(input.path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	before := input.info
	mtime := before.ModTime()
	if err := os.Chtimes(input.path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(input.path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || before.Size() != after.Size() || !mtime.Equal(after.ModTime()) {
		t.Fatalf("writing %q did not preserve file identity, size and mtime", content)
	}
}

func TestSnapshotContentSameMtime(t *testing.T) {
	a, input := newSnapshotAction(t)
	if got := changedInput(a); got != "" {
		t.Fatalf("changedInput before edit = %q, want no change", got)
	}
	rewriteSnapshotInput(t, input, "package b\n")
	if got := changedInput(a); got != input.path {
		t.Fatalf("changedInput after same-size edit = %q, want %q", got, input.path)
	}
}

func TestSnapshotUnchangedStaysClean(t *testing.T) {
	a, _ := newSnapshotAction(t)
	for i := range 2 {
		if got := changedInput(a); got != "" {
			t.Fatalf("changedInput call %d = %q, want no change", i+1, got)
		}
	}
}

func TestSnapshotChangeIsLatched(t *testing.T) {
	a, input := newSnapshotAction(t)
	rewriteSnapshotInput(t, input, "package b\n")
	if got := changedInput(a); got != input.path {
		t.Fatalf("changedInput after edit = %q, want %q", got, input.path)
	}
	rewriteSnapshotInput(t, input, snapshotOriginal)
	if got := changedInput(a); got != input.path {
		t.Fatalf("changedInput after restore = %q, want %q", got, input.path)
	}
}

func TestSnapshotSkipsUnreadableInput(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires mode 000 to deny read access")
	}
	path := filepath.Join(t.TempDir(), "asset.syso")
	if err := os.WriteFile(path, []byte("asset"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	var b Builder
	hash := b.fileHash(path)
	if hash != "" {
		t.Skipf("%s is readable despite mode 000", path)
	}

	a, input := newSnapshotAction(t, inputFile{path: path, hash: hash})
	if got := changedInput(a); got != "" {
		t.Fatalf("changedInput before edit = %q, want no change", got)
	}
	rewriteSnapshotInput(t, input, "package b\n")
	if got := changedInput(a); got != input.path {
		t.Fatalf("changedInput after edit = %q, want %q", got, input.path)
	}
}

func TestSnapshotRemovedInput(t *testing.T) {
	a, input := newSnapshotAction(t)
	if err := os.Remove(input.path); err != nil {
		t.Fatal(err)
	}
	if got := changedInput(a); got != input.path {
		t.Fatalf("changedInput after removal = %q, want %q", got, input.path)
	}
}

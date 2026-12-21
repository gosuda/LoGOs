// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"internal/testenv"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDiskCacheTrimLogosLowered(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	now := time.Unix(1000000000, 0)
	c.now = func() time.Time { return now }

	writeLowered := func(hashDir, content string, mtime time.Time) string {
		t.Helper()
		path := filepath.Join(dir, "logos-lowered", hashDir, "example.go")
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Dir(path), mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return path
	}
	wantContent := func(path, want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", path, data, want)
		}
	}
	writeTrimTimer := func(lastTrim time.Time) {
		t.Helper()
		data := strconv.FormatInt(lastTrim.Unix(), 10)
		if err := os.WriteFile(filepath.Join(dir, "trim.txt"), []byte(data), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	trim := func() {
		t.Helper()
		if err := c.Trim(); err != nil {
			if testenv.SyscallIsNotSupported(err) {
				t.Skipf("skipping: Trim is unsupported (%v)", err)
			}
			t.Fatal(err)
		}
	}

	cutoff := now.Add(-trimLimit - mtimeInterval)
	stalePath := writeLowered(strings.Repeat("a", 64), "package stale\n", cutoff.Add(-time.Hour))
	freshPath := writeLowered(strings.Repeat("b", 64), "package fresh\n", cutoff.Add(time.Hour))
	wantContent(stalePath, "package stale\n")
	wantContent(freshPath, "package fresh\n")

	writeTrimTimer(now.Add(-time.Hour))
	trim()
	wantContent(stalePath, "package stale\n")
	wantContent(freshPath, "package fresh\n")

	writeTrimTimer(now.Add(-trimInterval - time.Hour))
	trim()
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("stat stale lowered file: err = %v, want not-exist", err)
	}
	wantContent(freshPath, "package fresh\n")
}

func TestDiskCacheTrimLoweredPublication(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	now := time.Unix(1000000000, 0)
	c.now = func() time.Time { return now }

	cutoff := now.Add(-trimLimit - mtimeInterval)
	stale := cutoff.Add(-time.Hour)
	fresh := cutoff.Add(time.Hour)

	hashDir := filepath.Join(dir, "logos-lowered", strings.Repeat("c", 64))
	if err := os.MkdirAll(hashDir, 0o777); err != nil {
		t.Fatal(err)
	}

	writeFile := func(name, content string, mtime time.Time) string {
		t.Helper()
		path := filepath.Join(hashDir, name)
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
		return path
	}
	wantContent := func(path, want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", path, data, want)
		}
	}

	orphanPath := writeFile(".tmp-orphan", "package orphan\n", stale)
	publishingPath := writeFile(".tmp-publishing", "package publishing\n", fresh)
	stalePath := writeFile("stale.go", "package stale\n", stale)
	freshPath := writeFile("fresh.go", "package fresh\n", fresh)
	notesPath := writeFile("notes.txt", "notes\n", stale)

	data := strconv.FormatInt(now.Add(-trimInterval-time.Hour).Unix(), 10)
	if err := os.WriteFile(filepath.Join(dir, "trim.txt"), []byte(data), 0o666); err != nil {
		t.Fatal(err)
	}

	if err := os.Chtimes(hashDir, stale, stale); err != nil {
		t.Fatal(err)
	}

	if err := c.Trim(); err != nil {
		if testenv.SyscallIsNotSupported(err) {
			t.Skipf("skipping: Trim is unsupported (%v)", err)
		}
		t.Fatal(err)
	}

	for _, path := range []string{orphanPath, stalePath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat %s: err = %v, want not-exist", path, err)
		}
	}
	wantContent(publishingPath, "package publishing\n")
	wantContent(freshPath, "package fresh\n")
	wantContent(notesPath, "notes\n")
}

func TestTrimLoweredUnavailableGuard(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	root := filepath.Join(dir, "logos-lowered")
	lockPath := filepath.Join(root, ".lock")
	lockOccupantPath := filepath.Join(lockPath, "occupant")
	if err := os.MkdirAll(lockPath, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockOccupantPath, []byte("guard\n"), 0o666); err != nil {
		t.Fatal(err)
	}

	cutoff := time.Unix(1000000000, 0)
	stale := cutoff.Add(-time.Hour)

	staleDir := filepath.Join(root, strings.Repeat("a", 64))
	stalePath := filepath.Join(staleDir, "example.go")
	if err := os.MkdirAll(staleDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stalePath, []byte("package stale\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stalePath, stale, stale); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleDir, stale, stale); err != nil {
		t.Fatal(err)
	}

	emptyDir := filepath.Join(root, strings.Repeat("b", 64))
	if err := os.MkdirAll(emptyDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(emptyDir, stale, stale); err != nil {
		t.Fatal(err)
	}

	// A nonempty directory at .lock makes opening the regular lock file fail, so trim must delete nothing.
	c.trimLowered(cutoff)

	lockInfo, err := os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if !lockInfo.IsDir() {
		t.Fatalf("%s mode = %v, want directory", lockPath, lockInfo.Mode())
	}
	data, err := os.ReadFile(lockOccupantPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "guard\n" {
		t.Fatalf("%s = %q, want %q", lockOccupantPath, data, "guard\n")
	}
	data, err = os.ReadFile(stalePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "package stale\n" {
		t.Fatalf("%s = %q, want %q", stalePath, data, "package stale\n")
	}
	staleInfo, err := os.Stat(staleDir)
	if err != nil {
		t.Fatal(err)
	}
	if !staleInfo.IsDir() {
		t.Fatalf("%s mode = %v, want directory", staleDir, staleInfo.Mode())
	}
	entries, err := os.ReadDir(emptyDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("%s entries = %v, want none", emptyDir, entries)
	}

	tmp, err := os.CreateTemp(emptyDir, ".tmp-*")
	if err != nil {
		t.Fatalf("CreateTemp in empty hash dir: %v", err)
	}
	tmpPath := tmp.Name()
	if filepath.Dir(tmpPath) != emptyDir {
		t.Fatalf("CreateTemp path = %s, want directory %s", tmpPath, emptyDir)
	}
	if _, err := tmp.Write([]byte("package published\n")); err != nil {
		t.Fatal(err)
	}
	if err := tmp.Close(); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(tmpPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "package published\n" {
		t.Fatalf("%s = %q, want %q", tmpPath, data, "package published\n")
	}
	if err := os.Remove(tmpPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(emptyDir, stale, stale); err != nil {
		t.Fatal(err)
	}

	if err := os.RemoveAll(lockPath); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("stat %s: err = %v, want not-exist", lockPath, err)
	}
	c.trimLowered(cutoff)
	for _, path := range []string{stalePath, staleDir, emptyDir} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("stat %s: err = %v, want not-exist", path, err)
		}
	}
	lockInfo, err = os.Stat(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	if !lockInfo.Mode().IsRegular() {
		t.Fatalf("%s mode = %v, want regular file", lockPath, lockInfo.Mode())
	}
}

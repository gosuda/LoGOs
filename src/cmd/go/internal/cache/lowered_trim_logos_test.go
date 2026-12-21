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

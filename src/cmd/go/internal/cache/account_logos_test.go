// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScanDiskCacheNonexistentStaysAbsent(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	s, err := ScanDiskCache(root, ScanOptions{})
	if err == nil || s.Complete || s.CanAuthorizeEviction() {
		t.Errorf("scan of missing root = %+v, %v; want error and unusable snapshot", s, err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("Lstat after scan = %v, want nonexistent root", err)
	}
}

func TestScanDiskCacheInventory(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(id int, data string) string {
		t.Helper()
		out, _, err := c.Put(dummyID(id), strings.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		return c.fileName(out, "d")
	}
	shared := put(1, "shared payload")
	if put(2, "shared payload") != shared {
		t.Fatal("fixture did not share an output")
	}
	empty := put(3, "")
	out, _, err := c.PutExecutable(dummyID(4), "tool", strings.NewReader("executable"))
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(c.fileName(out, "d"), "tool")
	if err := c.putIndexEntry(dummyID(6), dummyID(99), 42, true); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for i := 1; i <= 6; i++ {
		actions = append(actions, c.fileName(dummyID(i), "a"))
	}
	orphan := c.fileName(dummyID(88), "d")
	seed := filepath.Join(c.FuzzDir(), "pkg", "corpus")
	if err := os.MkdirAll(filepath.Dir(seed), 0777); err != nil {
		t.Fatal(err)
	}
	trim := filepath.Join(dir, "trim.txt")
	notes := filepath.Join(dir, "00", "notes.tmp")
	for path, data := range map[string]string{
		actions[4]: "v1 truncated",
		orphan:     "orphan",
		seed:       "fuzz seed",
		trim:       "1000000000",
		notes:      "not cache data",
	} {
		if err := os.WriteFile(path, []byte(data), 0666); err != nil {
			t.Fatal(err)
		}
	}

	old := time.Unix(1000000000, 0)
	for _, path := range []string{actions[0], shared, empty, filepath.Dir(tool), tool, trim} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	type state struct {
		mode  fs.FileMode
		mtime time.Time
		data  string
	}
	tree := func() map[string]state {
		files := make(map[string]state)
		err := filepath.Walk(dir, func(path string, info fs.FileInfo, err error) error {
			if err != nil {
				return err
			}
			var data []byte
			if info.Mode().IsRegular() {
				data, err = os.ReadFile(path)
				if err != nil {
					return err
				}
			}
			files[path] = state{info.Mode(), info.ModTime(), string(data)}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	before := tree()
	now := time.Unix(1700000000, 0)
	s, err := c.ScanUsage(ScanOptions{
		Now:         func() time.Time { return now },
		IsProtected: func(path string, _ fs.FileInfo) bool { return path == tool || path == seed },
	})
	after := tree()
	for path, want := range before {
		if got, ok := after[path]; !ok || got != want {
			t.Errorf("scan changed %s: %+v -> %+v (present=%t)", path, want, got, ok)
		}
		delete(after, path)
	}
	if len(after) != 0 {
		t.Errorf("scan created entries: %v", after)
	}
	if err != nil || !s.Complete || !s.CanAuthorizeEviction() || len(s.ScanErrors) != 0 || s.Root != dir || !s.ScannedAt.Equal(now) {
		t.Fatalf("expected complete scan of %s at %v, got %+v, %v", dir, now, s, err)
	}
	if s.IncompleteEntries != 1 || s.MissingTargets != 1 || s.UnreferencedPayloads != 1 || s.HardLinksDeduplicated != 0 {
		t.Errorf("want one truncated action, one missing target, one orphan and no hard links: %+v", s)
	}

	checkStoredFiles := func(name string, got UsageCounts, paths ...string) {
		t.Helper()
		var logical, allocated int64
		var estimated bool
		for _, path := range paths {
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			logical += info.Size()
			sys := reflect.Indirect(reflect.ValueOf(info.Sys()))
			if sys.Kind() == reflect.Struct {
				if blocks := sys.FieldByName("Blocks"); blocks.IsValid() {
					allocated += blocks.Convert(reflect.TypeFor[int64]()).Int() * 512
					continue
				}
			}
			allocated += info.Size()
			estimated = true
		}
		if got.Files != int64(len(paths)) || got.LogicalBytes != logical || got.AllocatedBytes != allocated || got.AllocatedEstimated != estimated {
			t.Errorf("%s = %+v, want %d files, %d logical and %d allocated bytes (estimated=%t)", name, got, len(paths), logical, allocated, estimated)
		}
	}
	checkStoredFiles("Actions", s.Actions, actions...)
	checkStoredFiles("Payloads", s.Payloads, shared, empty, orphan)
	checkStoredFiles("Executables", s.Executables, tool)
	checkStoredFiles("Fuzz", s.Fuzz, seed)
	checkStoredFiles("Unclassified", s.Unclassified, trim, notes)
	checkStoredFiles("Managed", s.Managed, append(actions, shared, empty, orphan, tool)...)
	checkStoredFiles("Protected", s.Protected, tool)
	checkStoredFiles("Unmanaged", s.Unmanaged, seed, trim, notes)
}

func TestScanDiskCacheWrongShard(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{1, 2} {
		if err := c.putIndexEntry(dummyID(id), dummyID(id+10), 3, true); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(c.fileName(dummyID(id+10), "d"), []byte("abc"), 0666); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{c.fileName(dummyID(1), "a"), c.fileName(dummyID(12), "d")} {
		if err := os.Rename(path, filepath.Join(dir, "00", filepath.Base(path))); err != nil {
			t.Fatal(err)
		}
	}
	s, err := ScanDiskCache(dir, ScanOptions{})
	if err != nil || !s.Complete || s.Actions.Files != 1 || s.Payloads.Files != 1 || s.Managed.Files != 2 ||
		s.Unclassified.Files != 2 || s.Unmanaged.Files != 2 || s.MissingTargets != 1 || s.UnreferencedPayloads != 1 || s.IncompleteEntries != 0 {
		t.Fatalf("wrong-shard files must neither supply nor reference outputs: %+v, %v", s, err)
	}
}

func TestScanDiskCacheMalformedExecutable(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
	}{
		{"empty", nil},
		{"multiple", []string{"tool", "other"}},
		{"nested", []string{"sub/tool"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			out := dummyID(42)
			if err := c.putIndexEntry(dummyID(1), out, 1, true); err != nil {
				t.Fatal(err)
			}
			dir := c.fileName(out, "d")
			if err := os.Mkdir(dir, 0777); err != nil {
				t.Fatal(err)
			}
			for _, name := range tc.files {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("x"), 0666); err != nil {
					t.Fatal(err)
				}
			}
			s, err := c.ScanUsage(ScanOptions{})
			n := int64(len(tc.files))
			if err != nil || !s.Complete || len(s.ScanErrors) != 0 || s.IncompleteEntries != 1 || s.MissingTargets != 1 ||
				s.Executables.Files != n || s.Executables.LogicalBytes != n {
				t.Fatalf("want %d stored bytes but no resolvable executable: %+v, %v", n, s, err)
			}
		})
	}
}

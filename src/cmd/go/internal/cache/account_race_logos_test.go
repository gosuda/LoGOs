// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"internal/testenv"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

func safetyCache(t *testing.T) (*DiskCache, string, string) {
	t.Helper()
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.now = func() time.Time { return time.Unix(1700000000, 0) }
	id := ActionID(dummyID(1))
	out, _, err := c.Put(id, bytes.NewReader([]byte("original")))
	if err != nil {
		t.Fatal(err)
	}
	return c, c.fileName(id, "a"), c.fileName(out, "d")
}

func safetyCheckFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("%s: got %q, %v; want %q", path, got, err, want)
	}
}

func TestScanDiskCacheSafetyChangedAction(t *testing.T) {
	for _, change := range []string{"delete", "replace"} {
		t.Run(change, func(t *testing.T) {
			c, action, payload := safetyCache(t)
			before, err := c.ScanUsage(ScanOptions{})
			if err != nil || !before.Complete || !before.CanAuthorizeEviction() || before.Managed.Files != 2 {
				t.Fatalf("initial scan: %+v, %v", before, err)
			}
			record, err := os.ReadFile(action)
			if err != nil {
				t.Fatal(err)
			}
			changed := false
			partial, err := c.ScanUsage(ScanOptions{
				Now: func() time.Time { return c.now().Add(time.Hour) },
				IsProtected: func(path string, info fs.FileInfo) bool {
					if path != action || changed {
						return false
					}
					changed = true
					if err := os.Rename(action, filepath.Join(t.TempDir(), "retained-inode")); err != nil {
						t.Fatal(err)
					}
					if change == "delete" {
						return false
					}
					if err := os.WriteFile(action, record, info.Mode().Perm()); err != nil {
						t.Fatal(err)
					}
					return false
				},
			})
			if !changed || partial.Complete || partial.CanAuthorizeEviction() || (err == nil && len(partial.ScanErrors) == 0) {
				t.Fatalf("changed=%t, scan: %+v, %v", changed, partial, err)
			}
			if last, ok := c.LastUsageSnapshot(); !ok || !reflect.DeepEqual(last, before) {
				t.Fatalf("last snapshot after %s: %+v, want %+v", change, last, before)
			}
			safetyCheckFile(t, payload, []byte("original"))
			if change == "replace" {
				safetyCheckFile(t, action, record)
			} else if _, err := os.Lstat(action); !os.IsNotExist(err) {
				t.Fatalf("removed action: Lstat error = %v, want not exist", err)
			}
		})
	}
}

const (
	lateOriginal = "old"
	lateUpdated  = "changed contents"
)

func TestScanDiskCacheSafetyChangedVisitedShard(t *testing.T) {
	safetyLateChange(t, func(c *DiskCache, first OutputID) (file, stamp string) {
		first[1]++
		file = c.fileName(first, "d")
		return file, filepath.Dir(file)
	}, 3, int64(2*len(lateOriginal)+len(lateUpdated)))
}

func TestScanDiskCacheSafetyChangedCountedPayload(t *testing.T) {
	safetyLateChange(t, func(c *DiskCache, first OutputID) (file, stamp string) {
		file = c.fileName(first, "d")
		return file, file
	}, 2, int64(len(lateOriginal)+len(lateUpdated)))
}

func safetyLateChange(t *testing.T, target func(*DiskCache, OutputID) (file, stamp string), wantFiles, wantBytes int64) {
	t.Helper()
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]OutputID)
	for _, id := range []OutputID{{1}, {2}} {
		path := c.fileName(id, "d")
		ids[path] = id
		if err := os.WriteFile(path, []byte(lateOriginal), 0666); err != nil {
			t.Fatal(err)
		}
	}
	before, err := c.ScanUsage(ScanOptions{})
	if err != nil || !before.Complete || !before.CanAuthorizeEviction() || before.Payloads.Files != 2 || before.Payloads.LogicalBytes != 2*int64(len(lateOriginal)) {
		t.Fatalf("initial scan: %+v, %v", before, err)
	}

	var first, changed string
	partial, err := c.ScanUsage(ScanOptions{
		Now: func() time.Time { return c.now().Add(time.Hour) },
		IsProtected: func(path string, info fs.FileInfo) bool {
			if _, ok := ids[path]; !ok || changed != "" || !info.Mode().IsRegular() {
				return false
			}
			if first == "" {
				first = path
			}
			if filepath.Dir(path) == filepath.Dir(first) {
				return false
			}
			file, stamp := target(c, ids[first])
			prev, err := os.Stat(stamp)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(lateUpdated), 0666); err != nil {
				t.Fatal(err)
			}
			mtime := prev.ModTime().Add(-time.Hour)
			if err := os.Chtimes(stamp, mtime, mtime); err != nil {
				t.Fatal(err)
			}
			changed = file
			return false
		},
	})
	if changed == "" || partial.Complete || partial.CanAuthorizeEviction() || (err == nil && len(partial.ScanErrors) == 0) {
		t.Fatalf("changed=%q, scan: %+v, %v", changed, partial, err)
	}
	if last, ok := c.LastUsageSnapshot(); !ok || !reflect.DeepEqual(last, before) {
		t.Fatalf("last snapshot: %+v, want %+v", last, before)
	}
	safetyCheckFile(t, changed, []byte(lateUpdated))
	final, err := c.ScanUsage(ScanOptions{})
	if err != nil || !final.Complete || !final.CanAuthorizeEviction() || int64(final.Payloads.Files) != wantFiles || final.Payloads.LogicalBytes != wantBytes || int64(final.Managed.Files) != wantFiles || final.Managed.LogicalBytes != wantBytes {
		t.Fatalf("settled scan: %+v, %v; want %d payloads, %d bytes", final, err, wantFiles, wantBytes)
	}
}

func TestScanDiskCacheSafetySymlinks(t *testing.T) {
	testenv.MustHaveSymlink(t)
	for _, kind := range []string{"root", "shard", "action", "payload"} {
		t.Run(kind, func(t *testing.T) {
			c, action, payload := safetyCache(t)
			paths := map[string]struct{ link, probe string }{"root": {c.dir, action}, "shard": {filepath.Dir(action), action}, "action": {action, action}, "payload": {payload, payload}}[kind]
			link, probe := paths.link, paths.probe
			want, err := os.ReadFile(probe)
			if err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(probe)
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(t.TempDir(), "external")
			if err := os.Rename(link, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			s, err := c.ScanUsage(ScanOptions{IsProtected: func(path string, info fs.FileInfo) bool {
				if os.SameFile(info, before) {
					t.Errorf("classified external file through %s", path)
				}
				return false
			}})
			if s.Complete || s.CanAuthorizeEviction() || (err == nil && len(s.ScanErrors) == 0 && s.SymlinksSkipped == 0) {
				t.Fatalf("scan through %s symlink: %+v, %v", kind, s, err)
			}
			if _, ok := c.LastUsageSnapshot(); ok {
				t.Fatal("published a snapshot with a managed symlink")
			}
			if got, err := os.Readlink(link); err != nil || got != target {
				t.Fatalf("link now points to %q, %v; want %q", got, err, target)
			}
			safetyCheckFile(t, probe, want)
			after, err := os.Stat(probe)
			if err != nil || !os.SameFile(before, after) || !after.ModTime().Equal(before.ModTime()) {
				t.Fatalf("target changed: before=%v after=%v err=%v", before, after, err)
			}
		})
	}
}

func TestScanDiskCacheSafetyConcurrentTrimAndPut(t *testing.T) {
	c, action, payload := safetyCache(t)
	old := c.now().Add(-trimLimit - 2*mtimeInterval)
	if err := os.Chtimes(action, old, old); err != nil {
		t.Fatal(err)
	}
	id := ActionID(dummyID(2))
	var out OutputID
	var putErr, trimErr error
	started := false
	partial, err := c.ScanUsage(ScanOptions{IsProtected: func(path string, _ fs.FileInfo) bool {
		if started || path != action {
			return false
		}
		started = true
		var wg sync.WaitGroup
		wg.Go(func() { out, _, putErr = c.Put(id, bytes.NewReader([]byte("new output"))) })
		wg.Go(func() { trimErr = c.Trim() })
		wg.Wait()
		return false
	}})
	if !started || putErr != nil || trimErr != nil {
		t.Fatalf("started=%t, Put: %v, Trim: %v", started, putErr, trimErr)
	}
	if partial.Complete || partial.CanAuthorizeEviction() {
		t.Fatalf("authorized changing scan: %+v, %v", partial, err)
	}
	want := map[string]bool{payload: true, c.fileName(id, "a"): true, c.fileName(out, "d"): true, filepath.Join(c.dir, "trim.txt"): true}
	managedBytes := safetyManagedBytes(t, c.dir, want)
	safetyCheckFile(t, payload, []byte("original"))
	safetyCheckFile(t, c.fileName(out, "d"), []byte("new output"))
	final, err := c.ScanUsage(ScanOptions{})
	if err != nil || !final.Complete || !final.CanAuthorizeEviction() || final.Managed.Files != 3 || final.Managed.LogicalBytes != managedBytes || final.Actions.Files != 1 || final.Payloads.Files != 2 || final.UnreferencedPayloads != 1 || final.MissingTargets != 0 {
		t.Fatalf("settled scan: %+v, %v; want %d managed bytes", final, err, managedBytes)
	}
}

func safetyManagedBytes(t *testing.T, dir string, want map[string]bool) int64 {
	t.Helper()
	var managedBytes int64
	if err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !want[path] || !d.Type().IsRegular() {
			t.Errorf("unexpected file %s (%s)", path, d.Type())
		}
		delete(want, path)
		if d.Name() != "trim.txt" {
			info, err := d.Info()
			if err != nil {
				return err
			}
			managedBytes += info.Size()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(want) != 0 {
		t.Fatalf("missing files: %v", want)
	}
	return managedBytes
}

func TestScanDiskCacheSafetyDebugTrim(t *testing.T) {
	previous := DebugTest
	defer func() { DebugTest = previous }()
	DebugTest = false
	c, _, _ := safetyCache(t)
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.LastUsageSnapshot(); ok {
		t.Fatal("non-debug trim published a snapshot")
	}
	DebugTest = true
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.LastUsageSnapshot(); ok {
		t.Fatal("debug trim published before it was due")
	}
	due := c.now().Add(trimInterval)
	c.now = func() time.Time { return due }
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	s, ok := c.LastUsageSnapshot()
	if !ok || !s.Complete || !s.CanAuthorizeEviction() || s.Actions.Files != 1 || s.Payloads.Files != 1 || s.Payloads.LogicalBytes != int64(len("original")) {
		t.Fatalf("due debug trim: snapshot=%+v, published=%t", s, ok)
	}
}

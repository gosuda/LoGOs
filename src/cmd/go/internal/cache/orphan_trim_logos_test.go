// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestPostCleanAndTrimReclaimCorruptIndexesAndOrphanPayloads(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1760000000, 0)
	c.now = func() time.Time { return now }

	liveKey := ActionID{0x12, 0x34, 0x56}
	livePayload := []byte("live-referenced-payload")
	if err := PutBytes(c, liveKey, livePayload); err != nil {
		t.Fatal(err)
	}
	liveEntry, err := c.Get(liveKey)
	if err != nil {
		t.Fatal(err)
	}
	livePayloadPath := c.fileName(liveEntry.OutputID, "d")
	oldOrphanTime := now.Add(-sweepSafetyWindow - 2*time.Hour)
	if err := os.Chtimes(livePayloadPath, oldOrphanTime, oldOrphanTime); err != nil {
		t.Fatal(err)
	}

	shard12 := filepath.Join(dir, "12")
	if err := os.MkdirAll(shard12, 0o777); err != nil {
		t.Fatal(err)
	}
	staleCorruptIdx := filepath.Join(shard12, "12"+strings.Repeat("a", 62)+"-a")
	freshCorruptIdx := filepath.Join(shard12, "12"+strings.Repeat("b", 62)+"-a")
	staleEmptyExecDir := filepath.Join(shard12, "12"+strings.Repeat("c", 62)+"-d")
	if err := os.WriteFile(staleCorruptIdx, []byte("corrupt-entry"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(freshCorruptIdx, []byte("inflight-entry"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(staleEmptyExecDir, 0o777); err != nil {
		t.Fatal(err)
	}
	stale5m := now.Add(-10 * time.Minute)
	fresh1m := now.Add(-1 * time.Minute)
	if err := os.Chtimes(staleCorruptIdx, stale5m, stale5m); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(freshCorruptIdx, fresh1m, fresh1m); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(staleEmptyExecDir, stale5m, stale5m); err != nil {
		t.Fatal(err)
	}
	c.noteShardWrite(0x12)

	if err := os.WriteFile(filepath.Join(dir, "trim.txt"), []byte(strconv.FormatInt(now.Unix(), 10)), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Lstat(staleCorruptIdx); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale corrupt -a index survived post-compilation Close: err=%v", err)
	}
	if _, err := os.Lstat(staleEmptyExecDir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("stale empty -d executable dir survived post-compilation Close: err=%v", err)
	}
	if _, err := os.Lstat(freshCorruptIdx); err != nil {
		t.Errorf("fresh (<5m) -a file prematurely removed on Close: %v", err)
	}

	shard34 := filepath.Join(dir, "34")
	if err := os.MkdirAll(shard34, 0o777); err != nil {
		t.Fatal(err)
	}
	oldOrphanFile := filepath.Join(shard34, "34"+strings.Repeat("d", 62)+"-d")
	oldOrphanExecDir := filepath.Join(shard34, "34"+strings.Repeat("e", 62)+"-d")
	oldOrphanExecBin := filepath.Join(oldOrphanExecDir, "app")
	recentOrphanFile := filepath.Join(shard34, "34"+strings.Repeat("f", 62)+"-d")
	if err := os.WriteFile(oldOrphanFile, []byte("superseded-archive"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(oldOrphanExecDir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldOrphanExecBin, []byte("superseded-exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recentOrphanFile, []byte("recent-unreferenced"), 0o666); err != nil {
		t.Fatal(err)
	}
	recentTime := now.Add(-2 * time.Hour)
	for _, p := range []string{oldOrphanFile, oldOrphanExecBin, oldOrphanExecDir} {
		if err := os.Chtimes(p, oldOrphanTime, oldOrphanTime); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(recentOrphanFile, recentTime, recentTime); err != nil {
		t.Fatal(err)
	}

	if err := os.Chtimes(freshCorruptIdx, stale5m, stale5m); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(dir, "trim.txt"))
	if err := c.Trim(); err != nil {
		t.Fatalf("Trim: %v", err)
	}
	for _, gone := range []string{oldOrphanFile, oldOrphanExecDir, freshCorruptIdx} {
		if _, err := os.Lstat(gone); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("orphan/corrupt junk %s survived Trim: err=%v", gone, err)
		}
	}
	for _, kept := range []string{livePayloadPath, recentOrphanFile} {
		if _, err := os.Lstat(kept); err != nil {
			t.Errorf("Trim removed live or recent payload %s: %v", kept, err)
		}
	}
}

func TestPutReusingOldPayloadRefreshesMtimeWithoutBudgetSweeper(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.sweep != nil {
		t.Fatal("expected Open without budget sweeper to leave c.sweep == nil")
	}
	now := time.Unix(1760000000, 0)
	c.now = func() time.Time { return now }

	seedKey := ActionID{0x01, 0xaa}
	payload := []byte("shared-payload-reused-with-budget-off")
	if err := PutBytes(c, seedKey, payload); err != nil {
		t.Fatal(err)
	}
	entry, err := c.Get(seedKey)
	if err != nil {
		t.Fatal(err)
	}
	// Remove the seed action index and age the payload past sweepSafetyWindow so
	// it looks like an unreferenced orphan prior to reuse.
	if err := os.Remove(c.fileName(seedKey, "a")); err != nil {
		t.Fatal(err)
	}
	payloadPath := c.fileName(entry.OutputID, "d")
	oldOrphanTime := now.Add(-sweepSafetyWindow - 3*time.Hour)
	if err := os.Chtimes(payloadPath, oldOrphanTime, oldOrphanTime); err != nil {
		t.Fatal(err)
	}

	// Reuse the existing payload via PutBytes while c.sweep == nil (LOGOSCACHEBUDGET=off),
	// then simulate a concurrent orphan sweep whose action-shard scan missed newKey by
	// removing newKey's index temporarily or verifying the refreshed mtime blocks deletion.
	newKey := ActionID{0xfe, 0xbb}
	if err := PutBytes(c, newKey, payload); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(payloadPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(now) {
		t.Fatalf("reused payload mtime = %v, want %v even with c.sweep == nil", info.ModTime(), now)
	}
	// Even if an in-flight trim scanned shard fe before newKey-a was written,
	// the refreshed payload mtime must protect payloadPath from reclamation.
	if err := os.Remove(c.fileName(newKey, "a")); err != nil {
		t.Fatal(err)
	}
	c.trimOrphanPayloads(now)
	if _, err := os.Lstat(payloadPath); err != nil {
		t.Fatalf("reused payload was deleted despite refreshed mtime: %v", err)
	}
}

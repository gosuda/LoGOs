// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cache

import (
	"bytes"
	"errors"
	"fmt"
	"internal/testenv"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func setEntryTimes(t *testing.T, c *DiskCache, id ActionID, out OutputID, when time.Time) {
	t.Helper()
	for _, p := range []string{c.fileName(id, "a"), c.fileName(out, "d")} {
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatalf("Chtimes(%s): %v", p, err)
		}
	}
}

// requireEvictLockSupport skips tests that require working cross-process
// shared and exclusive file locks on targets where evict_lock_other_logos.go returns
// errors.ErrUnsupported (such as AIX, Solaris, and Plan 9).
func requireEvictLockSupport(t *testing.T, dir string) {
	t.Helper()
	// Probe the same filesystem without creating the production lock file.
	f, err := os.CreateTemp(dir, "evict-lock-probe-")
	if err != nil {
		t.Fatalf("open lock probe: %v", err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	locked, lockErr := tryLockFileExclusive(f)
	if errors.Is(lockErr, errors.ErrUnsupported) {
		t.Skipf("skipping: exclusive eviction locks are unsupported (%v)", lockErr)
	}
	if lockErr != nil {
		t.Fatalf("probe exclusive lock: %v", lockErr)
	}
	if !locked {
		t.Fatalf("probe exclusive lock unexpectedly busy")
	}
	if err := unlockFile(f); err != nil {
		t.Fatalf("unlock probe: %v", err)
	}
	if err := lockFileShared(f); errors.Is(err, errors.ErrUnsupported) {
		t.Skipf("skipping: shared eviction locks are unsupported (%v)", err)
	} else if err != nil {
		t.Fatalf("probe shared lock: %v", err)
	}
	if err := unlockFile(f); err != nil {
		t.Fatalf("unlock shared probe: %v", err)
	}
}

func TestEvictOneUseBeforeReused(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1_700_000_000, 0)
	now := base
	c.now = func() time.Time { return now }

	payloadA := bytes.Repeat([]byte("a"), 8192)
	payloadB := bytes.Repeat([]byte("b"), 8192)
	payloadC := bytes.Repeat([]byte("c"), 8192)

	idA, idB, idC := ActionID(dummyID(1)), ActionID(dummyID(2)), ActionID(dummyID(3))
	outA, _, err := c.Put(idA, bytes.NewReader(payloadA))
	if err != nil {
		t.Fatal(err)
	}
	outB, _, err := c.Put(idB, bytes.NewReader(payloadB))
	if err != nil {
		t.Fatal(err)
	}
	outC, _, err := c.Put(idC, bytes.NewReader(payloadC))
	if err != nil {
		t.Fatal(err)
	}
	c.SetEvictPolicy(EvictPolicy{
		SoftBudgetBytes:   1 << 30,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	})
	// Mark B as reused via a Get hit; A and C remain one-use.
	if _, err := c.Get(idB); err != nil {
		t.Fatalf("Get(idB): %v", err)
	}
	if !c.hasReuseMarker(outB) {
		t.Fatalf("expected reuse marker for outB")
	}

	// Age A oldest, B slightly newer (or same age), C newest; all past grace.
	setEntryTimes(t, c, idA, outA, base.Add(-10*time.Hour))
	setEntryTimes(t, c, idB, outB, base.Add(-12*time.Hour)) // oldest overall, but reused!
	setEntryTimes(t, c, idC, outC, base.Add(-6*time.Hour))

	snap, err := ScanDiskCache(dir, ScanOptions{ManagedOnly: true, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	// Budget sized so evicting ~1/3 of managed bytes satisfies target ratio (0.75 * budget).
	budget := snap.Managed.AllocatedBytes
	policy := EvictPolicy{
		SoftBudgetBytes:   budget,
		TriggerRatio:      0.90,
		TargetRatio:       0.75,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	}

	res, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if !res.Triggered {
		t.Fatalf("expected eviction to trigger: %+v", res)
	}
	if res.OneUseReclaimedBytes == 0 || res.ReusedReclaimedBytes != 0 {
		t.Fatalf("expected one-use reclaimed before reused, got %+v", res)
	}
	// A (oldest one-use) must be gone; B (reused, even though older) must survive.
	if _, err := c.Get(idA); err == nil {
		t.Fatalf("expected one-use entry A to be evicted")
	}
	// Check survival with os.Stat so markUsed does not refresh idB's mtime
	// into MixedVersionGrace before Phase 2.
	if _, err := os.Stat(c.fileName(idB, "a")); err != nil {
		t.Fatalf("expected reused entry B action to survive Phase 1: %v", err)
	}
	if _, err := os.Stat(c.fileName(outB, "d")); err != nil {
		t.Fatalf("expected reused entry B output to survive Phase 1: %v", err)
	}

	// Phase 2: shrink budget sharply so remaining reused entry B must be reclaimed too.
	policy.SoftBudgetBytes = 1024
	policy.IgnoreBackoff = true
	res2, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict phase 2: %v", err)
	}
	if res2.ReusedReclaimedBytes == 0 {
		t.Fatalf("expected Phase 2 to reclaim stale reused entry B, got %+v", res2)
	}
	if _, err := c.Get(idB); err == nil {
		t.Fatalf("expected reused entry B to be evicted in Phase 2")
	}
	if c.hasReuseMarker(outB) {
		t.Fatalf("expected reuse marker for outB to be removed after eviction")
	}
}

func TestEvictSharedPayloadProtectedByNewerAction(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return base }

	shared := bytes.Repeat([]byte("s"), 8192)
	idOld, idFresh := ActionID(dummyID(11)), ActionID(dummyID(12))
	out1, _, err := c.Put(idOld, bytes.NewReader(shared))
	if err != nil {
		t.Fatal(err)
	}
	out2, _, err := c.Put(idFresh, bytes.NewReader(shared))
	if err != nil {
		t.Fatal(err)
	}
	if out1 != out2 {
		t.Fatalf("expected shared OutputID")
	}

	// Only idOld and -d look old; idFresh is still inside the grace window.
	oldTime := base.Add(-48 * time.Hour)
	if err := os.Chtimes(c.fileName(idOld, "a"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(c.fileName(out1, "d"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 24 * time.Hour,
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.ReclaimedOutputs != 0 || res.ReclaimedActions != 0 {
		t.Fatalf("shared payload with fresh action must not be evicted: %+v", res)
	}
	if _, err := os.Stat(c.fileName(out1, "d")); err != nil {
		t.Fatalf("shared payload missing: %v", err)
	}
	if _, err := c.Get(idFresh); err != nil {
		t.Fatalf("fresh action lost: %v", err)
	}
}

func TestEvictSingleLargeBuildBackoffAndProtectedShare(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	big := bytes.Repeat([]byte("L"), 16384)
	if err := PutBytes(c, ActionID(dummyID(21)), big); err != nil {
		t.Fatal(err)
	}

	var debugMsgs []string
	var deferReasons []string
	policy := EvictPolicy{
		SoftBudgetBytes:     4096, // smaller than the single build; must never be raised
		OneUseGrace:         1 * time.Hour,
		MixedVersionGrace:   24 * time.Hour,
		FruitlessBackoffMin: 5 * time.Minute,
		FruitlessBackoffMax: 30 * time.Minute,
		DebugLog:            func(msg string) { debugMsgs = append(debugMsgs, msg) },
		DeferOptionalWrites: func(reason string) { deferReasons = append(deferReasons, reason) },
	}

	res, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if !res.Triggered || res.SkippedReason != "no-reclaimable" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if res.ProtectedShare <= 0.99 {
		t.Fatalf("expected ~100%% protected share, got %.4f", res.ProtectedShare)
	}
	if len(debugMsgs) != 1 || !strings.Contains(debugMsgs[0], "share=") {
		t.Fatalf("expected debug log with protected share, got %v", debugMsgs)
	}
	if len(deferReasons) != 1 || deferReasons[0] != "no-reclaimable" {
		t.Fatalf("expected DeferOptionalWrites callback, got %v", deferReasons)
	}
	if policy.SoftBudgetBytes != 4096 {
		t.Fatalf("SoftBudgetBytes mutated to %d", policy.SoftBudgetBytes)
	}

	// Immediate retry must back off without rescanning.
	now = now.Add(1 * time.Minute)
	resBackoff, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict during backoff: %v", err)
	}
	if resBackoff.SkippedReason != "backoff" {
		t.Fatalf("expected backoff, got %+v", resBackoff)
	}

	// Advance past first backoff (5m): second fruitless sweep backs off 10m.
	now = now.Add(5 * time.Minute)
	res2, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict after first backoff: %v", err)
	}
	if res2.SkippedReason != "no-reclaimable" {
		t.Fatalf("expected sweep after backoff, got %+v", res2)
	}
	if got, want := res2.BackoffUntil.Sub(now), 10*time.Minute; got != want {
		t.Fatalf("exponential backoff = %v, want %v", got, want)
	}
}

func TestEvictActiveLeaseProtectsLongRunningCommand(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1_700_000_000, 0)
	now := t0
	c.now = func() time.Time { return now }

	idActive, idOld := ActionID(dummyID(31)), ActionID(dummyID(32))
	outActive, _, err := c.Put(idActive, bytes.NewReader(bytes.Repeat([]byte("A"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	outOld, _, err := c.Put(idOld, bytes.NewReader(bytes.Repeat([]byte("O"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	// idOld predates the lease by more than mtimeInterval (1h).
	setEntryTimes(t, c, idOld, outOld, t0.Add(-6*time.Hour))

	// Simulate a long-running command or `list -export` consumer starting at t0.
	lease := c.BeginActiveLease()
	defer lease.Close()

	// Jump clock far past MixedVersionGrace.
	now = t0.Add(48 * time.Hour)
	policy := EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	}
	res, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.ReclaimedOutputs == 0 {
		t.Fatalf("expected old pre-lease entry to be reclaimed: %+v", res)
	}
	if _, err := os.Stat(c.fileName(outOld, "d")); !os.IsNotExist(err) {
		t.Fatalf("expected outOld removed, err=%v", err)
	}
	if _, err := os.Stat(c.fileName(outActive, "d")); err != nil {
		t.Fatalf("active lease failed to protect outActive: %v", err)
	}

	// Closing the lease allows outActive to be reclaimed on the next sweep.
	if err := lease.Close(); err != nil {
		t.Fatalf("lease.Close: %v", err)
	}
	policy.IgnoreBackoff = true
	res2, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict after lease close: %v", err)
	}
	if res2.ReclaimedOutputs == 0 {
		t.Fatalf("expected outActive reclaimed after lease close: %+v", res2)
	}
	if _, err := os.Stat(c.fileName(outActive, "d")); !os.IsNotExist(err) {
		t.Fatalf("expected outActive removed after lease close, err=%v", err)
	}
}

func TestEvictMixedVersionGraceWindow(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	id := ActionID(dummyID(41))
	out, _, err := c.Put(id, bytes.NewReader(bytes.Repeat([]byte("m"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	// Older than OneUseGrace (1h) but newer than default MixedVersionGrace (24h).
	setEntryTimes(t, c, id, out, now.Add(-6*time.Hour))

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes: 1024,
		OneUseGrace:     1 * time.Hour,
		// MixedVersionGrace left 0 => defaults to 24h for stock/older tools without leases.
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.SkippedReason != "no-reclaimable" || res.ReclaimedOutputs != 0 {
		t.Fatalf("expected mixed-version grace to protect 6h-old entry: %+v", res)
	}
	if _, err := os.Stat(c.fileName(out, "d")); err != nil {
		t.Fatalf("entry missing despite mixed-version grace: %v", err)
	}
}

func TestEvictMalformedActionBlocksPayloadDeletion(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	id := ActionID(dummyID(51))
	out, _, err := c.Put(id, bytes.NewReader(bytes.Repeat([]byte("v"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	setEntryTimes(t, c, id, out, now.Add(-72*time.Hour))

	badPath := c.fileName(ActionID(dummyID(52)), "a")
	if err := os.WriteFile(badPath, []byte("corrupt-index"), 0o666); err != nil {
		t.Fatal(err)
	}

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.SkippedReason != "malformed-entries" || res.ReclaimedOutputs != 0 {
		t.Fatalf("expected malformed index to block deletion, got %+v", res)
	}
	if _, err := os.Stat(c.fileName(out, "d")); err != nil {
		t.Fatalf("payload deleted despite malformed index: %v", err)
	}
}

func TestEvictInterruptedSweepAndUnmanagedUntouched(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	// Simulate an interrupted sweep: old orphan -d with no -a, plus stale reuse marker.
	id := ActionID(dummyID(61))
	out, _, err := c.Put(id, bytes.NewReader(bytes.Repeat([]byte("o"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	c.SetEvictPolicy(EvictPolicy{
		SoftBudgetBytes:   1 << 30,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	})
	c.markOutputReused(out)
	old := now.Add(-72 * time.Hour)
	if err := os.Chtimes(c.fileName(out, "d"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(c.fileName(id, "a")); err != nil {
		t.Fatal(err)
	}

	staleOut := OutputID(dummyID(62))
	c.markOutputReused(staleOut)
	if err := os.Chtimes(c.reuseMarkerPath(staleOut), old, old); err != nil {
		t.Fatal(err)
	}

	// Unmanaged files: fuzz, unknown dir, and optional symlink.
	fuzzFile := filepath.Join(c.FuzzDir(), "pkg", "corpus")
	if err := os.MkdirAll(filepath.Dir(fuzzFile), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fuzzFile, []byte("fuzz-data"), 0o666); err != nil {
		t.Fatal(err)
	}
	otherFile := filepath.Join(dir, "custom", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(otherFile), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(otherFile, []byte("keep"), 0o666); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.bin")
	if err := os.WriteFile(outside, []byte("outside"), 0o666); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(dir, "00", fmt.Sprintf("%x-d", dummyID(63)))
	linkAdded := os.Symlink(outside, linkPath) == nil

	// ManagedOnly scan skips fuzz and custom directories.
	managedSnap, err := ScanDiskCache(dir, ScanOptions{ManagedOnly: true, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	if managedSnap.Fuzz.Files != 0 || managedSnap.Unclassified.Files != 0 {
		t.Fatalf("ManagedOnly scan should skip unmanaged dirs, got Fuzz=%d Unclassified=%d", managedSnap.Fuzz.Files, managedSnap.Unclassified.Files)
	}
	fullSnap, err := c.ScanUsage(ScanOptions{Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	if fullSnap.Fuzz.Files != 1 {
		t.Fatalf("full scan expected Fuzz.Files=1, got %d", fullSnap.Fuzz.Files)
	}

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.ReclaimedOutputs != 1 {
		t.Fatalf("expected orphan output reclaimed, got %+v", res)
	}
	if res.ReclaimedMarkers < 1 {
		t.Fatalf("expected stale reuse marker pruned, got %+v", res)
	}
	if _, err := os.Stat(fuzzFile); err != nil {
		t.Fatalf("fuzz file touched: %v", err)
	}
	if _, err := os.Stat(otherFile); err != nil {
		t.Fatalf("unclassified file touched: %v", err)
	}
	if linkAdded {
		if _, err := os.Stat(outside); err != nil {
			t.Fatalf("symlink target touched: %v", err)
		}
		if _, err := os.Lstat(linkPath); err != nil {
			t.Fatalf("symlink itself removed: %v", err)
		}
	}
}

func TestEvictWriteCheckIntervalOnTrim(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }
	c.SetEvictPolicy(EvictPolicy{
		SoftBudgetBytes:    1 << 20,
		WriteCheckInterval: 4096,
		OneUseGrace:        1 * time.Hour,
		MixedVersionGrace:  1 * time.Hour,
	})

	if err := PutBytes(c, ActionID(dummyID(71)), bytes.Repeat([]byte("w"), 1024)); err != nil {
		t.Fatal(err)
	}
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	first, ok := c.LastEvictResult()
	if !ok || first.SkippedReason != "below-trigger" {
		t.Fatalf("expected first Trim sweep below-trigger, got %+v (ok=%v)", first, ok)
	}

	// Small write below WriteCheckInterval should skip rescanning on exit.
	if err := PutBytes(c, ActionID(dummyID(72)), bytes.Repeat([]byte("x"), 512)); err != nil {
		t.Fatal(err)
	}
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	second, ok := c.LastEvictResult()
	if !ok || second.SkippedReason != "write-interval" {
		t.Fatalf("expected second Trim to skip via write-interval, got %+v (ok=%v)", second, ok)
	}

	// Writing >= WriteCheckInterval triggers a new scan.
	if err := PutBytes(c, ActionID(dummyID(73)), bytes.Repeat([]byte("y"), 5000)); err != nil {
		t.Fatal(err)
	}
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	third, ok := c.LastEvictResult()
	if !ok || third.SkippedReason != "below-trigger" {
		t.Fatalf("expected third Trim to rescan, got %+v (ok=%v)", third, ok)
	}
}

func TestEvictExecutableDir(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	id := ActionID(dummyID(81))
	out, _, err := c.PutExecutable(id, "demo", bytes.NewReader(bytes.Repeat([]byte("E"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	exeDir := c.fileName(out, "d")
	exeFile := filepath.Join(exeDir, "demo")
	old := now.Add(-48 * time.Hour)
	for _, p := range []string{c.fileName(id, "a"), exeFile, exeDir} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.ReclaimedOutputs != 1 || res.ReclaimedActions != 1 {
		t.Fatalf("expected executable dir reclaimed, got %+v", res)
	}
	if _, err := os.Stat(exeDir); !os.IsNotExist(err) {
		t.Fatalf("expected exeDir deleted, err=%v", err)
	}
}

func TestEvictConcurrentReadersAndCoalescing(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	for i := 0; i < 12; i++ {
		id := ActionID(dummyID(100 + i))
		data := bytes.Repeat([]byte{byte(i + 1)}, 2048)
		out, _, err := c.Put(id, bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if i < 6 {
			setEntryTimes(t, c, id, out, now.Add(-48*time.Hour))
		}
	}

	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				lease := c.BeginActiveLease()
				id := ActionID(dummyID(106 + (n+j)%6))
				if _, err := c.Get(id); err != nil {
					t.Errorf("fresh entry disappeared under concurrent eviction: %v", err)
				}
				_ = lease.Close()
			}
		}(g)
	}
	for s := 0; s < 4; s++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.Evict(EvictPolicy{
				SoftBudgetBytes:   4096,
				OneUseGrace:       1 * time.Hour,
				MixedVersionGrace: 1 * time.Hour,
				IgnoreBackoff:     true,
			})
		}()
	}
	wg.Wait()
}

func TestEvictHardLinkProtectedAlias(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("skipping inode hard-link test on windows")
	}
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	id1 := ActionID(dummyID(140))
	out1, _, err := c.Put(id1, bytes.NewReader(bytes.Repeat([]byte("H"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	p1 := c.fileName(out1, "d")
	info1, err := os.Lstat(p1)
	if err != nil {
		t.Fatal(err)
	}
	fid, _, _ := fileStatMeta(info1)
	if !fid.valid {
		t.Skip("filesystem does not expose inode identity")
	}

	out2 := OutputID(dummyID(141))
	p2 := c.fileName(out2, "d")
	if err := os.Link(p1, p2); err != nil {
		t.Fatalf("os.Link: %v", err)
	}
	old := now.Add(-48 * time.Hour)
	for _, p := range []string{c.fileName(id1, "a"), p1, p2} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
		IsProtected: func(path string, _ fs.FileInfo) bool {
			return path == p2
		},
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.ReclaimedOutputs != 0 {
		t.Fatalf("hard-linked output with protected alias must not be deleted: %+v", res)
	}
	if _, err := os.Stat(p1); err != nil {
		t.Fatalf("p1 deleted despite protected hard-link alias p2: %v", err)
	}
}

func TestEvictDisabledDoesNotLeakReuseMarkersAndTrimPrunesOrphans(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	id := ActionID(dummyID(150))
	out, _, err := c.Put(id, bytes.NewReader([]byte("hello")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(id); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if c.hasReuseMarker(out) {
		t.Fatalf("expected no reuse marker when eviction is disabled")
	}

	// Seed an old orphan marker with no corresponding -d file, then run Trim.
	orphanOut := OutputID(dummyID(151))
	marker := c.reuseMarkerPath(orphanOut)
	if err := os.MkdirAll(filepath.Dir(marker), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	old := now.Add(-6 * 24 * time.Hour)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	if err := c.Trim(); errors.Is(err, errors.ErrUnsupported) {
		// The trim.txt lock is independent of the eviction lock. Trim must
		// stop before deleting anything if this lock is unavailable.
		if _, err := os.Lstat(marker); err != nil {
			t.Fatalf("marker lost after unsupported Trim: %v", err)
		}
		return
	} else if err != nil {
		t.Fatalf("Trim: %v", err)
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("expected orphan reuse marker pruned by Trim, err=%v", err)
	}
}

func TestEvictCrossInstanceSmallWritesAccumulate(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	now := time.Unix(1_700_000_000, 0)
	policy := EvictPolicy{
		SoftBudgetBytes:    1 << 20,
		WriteCheckInterval: 4096,
		OneUseGrace:        1 * time.Hour,
		MixedVersionGrace:  1 * time.Hour,
	}

	c0, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	c0.now = func() time.Time { return now }
	c0.SetEvictPolicy(policy)
	if err := c0.Trim(); err != nil {
		t.Fatal(err)
	}

	// Three separate DiskCache instances each write < 4096 bytes, totaling > 4096.
	for i := 0; i < 3; i++ {
		ci, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		ci.now = func() time.Time { return now }
		ci.SetEvictPolicy(policy)
		if err := PutBytes(ci, ActionID(dummyID(160+i)), bytes.Repeat([]byte{byte(i + 1)}, 2000)); err != nil {
			t.Fatal(err)
		}
		if err := ci.Trim(); err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			res, ok := ci.LastEvictResult()
			if !ok || res.SkippedReason != "write-interval" {
				t.Fatalf("instance %d: expected write-interval, got %+v (ok=%v)", i, res, ok)
			}
		} else {
			res, ok := ci.LastEvictResult()
			if !ok || res.SkippedReason == "write-interval" {
				t.Fatalf("instance %d: expected accumulated writes to trigger scan, got %+v (ok=%v)", i, res, ok)
			}
		}
	}
}

func TestEvictLockUnsupportedAndOpenErrorBlockDeletion(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	id := ActionID(dummyID(170))
	out, _, err := c.Put(id, bytes.NewReader(bytes.Repeat([]byte("u"), 8192)))
	if err != nil {
		t.Fatal(err)
	}
	old := now.Add(-48 * time.Hour)
	setEntryTimes(t, c, id, out, old)

	orig := tryLockExclusive
	defer func() { tryLockExclusive = orig }()
	policy := EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       time.Hour,
		MixedVersionGrace: time.Hour,
	}
	for _, tc := range []struct {
		cause  error
		reason string
	}{
		{fs.ErrPermission, "lock-error"},
		{os.ErrInvalid, "lock-error"},
		{errors.ErrUnsupported, "lock-unsupported"},
	} {
		tryLockExclusive = func(*os.File) (bool, error) {
			return false, fmt.Errorf("lock: %w", tc.cause)
		}
		res, err := c.Evict(policy)
		if !errors.Is(err, tc.cause) || res.SkippedReason != tc.reason || res.Triggered {
			t.Fatalf("Evict with %v = %+v, %v", tc.cause, res, err)
		}
		for _, path := range []string{c.fileName(id, "a"), c.fileName(out, "d")} {
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("entry lost after %v: %v", tc.cause, err)
			}
		}
	}
}

func TestEvictCopyFileReuseRefreshesMtimeAndPreventsDeletion(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1_700_000_000, 0)
	now := base
	c.now = func() time.Time { return now }

	payload := bytes.Repeat([]byte("r"), 8192)
	id1 := ActionID(dummyID(180))
	out, _, err := c.Put(id1, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	old := base.Add(-48 * time.Hour)
	setEntryTimes(t, c, id1, out, old)

	// Advance clock and Put identical payload under a new action ID.
	now = base.Add(2 * time.Hour)
	id2 := ActionID(dummyID(181))
	out2, _, err := c.Put(id2, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	if out2 != out {
		t.Fatalf("expected identical output ID")
	}

	info, err := os.Stat(c.fileName(out, "d"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(now) {
		t.Fatalf("expected reused output mtime refreshed to %v, got %v", now, info.ModTime())
	}

	res, err := c.Evict(EvictPolicy{
		SoftBudgetBytes:   1024,
		OneUseGrace:       1 * time.Hour,
		MixedVersionGrace: 1 * time.Hour,
	})
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if res.ReclaimedOutputs != 0 {
		t.Fatalf("expected recently reused output to survive Evict, got %+v", res)
	}
	if _, err := os.Stat(c.fileName(out, "d")); err != nil {
		t.Fatalf("reused output disappeared: %v", err)
	}
}

func TestEvictPutOptionalCoordinatesAndTracksWrites(t *testing.T) {
	dir := t.TempDir()
	requireEvictLockSupport(t, dir)
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Unix(1_700_000_000, 0)
	now := base
	c.now = func() time.Time { return now }
	c.freeSpace.availableFn = func(string) (uint64, bool) { return 1 << 40, true }

	policy := EvictPolicy{
		SoftBudgetBytes:    1 << 20,
		WriteCheckInterval: 4096,
		OneUseGrace:        1 * time.Hour,
		MixedVersionGrace:  1 * time.Hour,
	}
	c.SetEvictPolicy(policy)
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}

	// PutOptional write >= WriteCheckInterval triggers a new Trim scan.
	payload := bytes.Repeat([]byte("p"), 5000)
	out, size, err := c.PutOptional(ActionID(dummyID(190)), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("PutOptional: %v", err)
	}
	if size != int64(len(payload)) {
		t.Fatalf("size = %d, want %d", size, len(payload))
	}
	if err := c.Trim(); err != nil {
		t.Fatal(err)
	}
	res, ok := c.LastEvictResult()
	if !ok || res.SkippedReason != "below-trigger" {
		t.Fatalf("expected PutOptional write to trigger Trim scan (below-trigger), got %+v (ok=%v)", res, ok)
	}

	// Age output past grace, then reuse identical bytes via PutOptional from a
	// separate DiskCache instance whose local eviction policy is disabled.
	old := base.Add(-48 * time.Hour)
	setEntryTimes(t, c, ActionID(dummyID(190)), out, old)

	now = base.Add(2 * time.Hour)
	writer, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	writer.now = func() time.Time { return now }
	writer.freeSpace.availableFn = func(string) (uint64, bool) { return 1 << 40, true }
	out2, _, err := writer.PutOptional(ActionID(dummyID(191)), bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("writer.PutOptional: %v", err)
	}
	if out2 != out {
		t.Fatalf("expected identical output ID")
	}
	info, err := os.Stat(c.fileName(out, "d"))
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(now) {
		t.Fatalf("expected PutOptional reuse mtime refreshed to %v, got %v", now, info.ModTime())
	}
	// Ensure eviction respects the refreshed output mtime.
	policy.SoftBudgetBytes = 1024
	policy.IgnoreBackoff = true
	evRes, err := c.Evict(policy)
	if err != nil {
		t.Fatalf("Evict: %v", err)
	}
	if evRes.ReclaimedOutputs != 0 {
		t.Fatalf("expected output reused via PutOptional to survive Evict, got %+v", evRes)
	}
}

func TestEvictCopyFileReusePermissionDeniedChtimes(t *testing.T) {
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	c.now = func() time.Time { return now }

	payload := bytes.Repeat([]byte("s"), 4096)
	exePayload := bytes.Repeat([]byte("e"), 4096)
	id1 := ActionID(dummyID(201))
	out1, _, err := c.Put(id1, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	exeID1 := ActionID(dummyID(202))
	if _, _, err := c.PutExecutable(exeID1, "tool", bytes.NewReader(exePayload)); err != nil {
		t.Fatal(err)
	}

	orig := chtimesFunc
	defer func() { chtimesFunc = orig }()
	chtimesFunc = func(name string, atime, mtime time.Time) error {
		return &fs.PathError{Op: "chtimes", Path: name, Err: fs.ErrPermission}
	}

	// Non-owner rebuilds producing identical bytes must still succeed for
	// regular, executable, and zero-size payloads when Chtimes returns EPERM.
	out2, _, err := c.Put(ActionID(dummyID(203)), bytes.NewReader(payload))
	if err != nil || out2 != out1 {
		t.Fatalf("Put reuse with EPERM Chtimes failed: out=%x err=%v", out2, err)
	}
	if _, _, err := c.PutExecutable(ActionID(dummyID(204)), "tool", bytes.NewReader(exePayload)); err != nil {
		t.Fatalf("PutExecutable reuse with EPERM Chtimes failed: %v", err)
	}
	if _, _, err := c.Put(ActionID(dummyID(205)), bytes.NewReader(nil)); err != nil {
		t.Fatalf("Put zero-byte with EPERM Chtimes failed: %v", err)
	}

	// os.ErrNotExist during refresh on an existing regular payload must fall
	// through and rewrite cleanly rather than failing.
	calls := 0
	chtimesFunc = func(name string, atime, mtime time.Time) error {
		calls++
		if calls == 1 {
			_ = os.Remove(name)
			return &fs.PathError{Op: "chtimes", Path: name, Err: os.ErrNotExist}
		}
		return orig(name, atime, mtime)
	}
	if _, _, err := c.Put(ActionID(dummyID(206)), bytes.NewReader(payload)); err != nil {
		t.Fatalf("Put reuse with disappeared output failed: %v", err)
	}
	if calls < 2 {
		t.Fatalf("expected rewrite after disappeared payload, chtimes calls = %d", calls)
	}
	got, err := os.ReadFile(c.fileName(out1, "d"))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("rewritten payload mismatch: err=%v len=%d", err, len(got))
	}
}

func TestCleanReuseMarkersConcurrentShardWrite(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, evictReuseDirName)
	shard := filepath.Join(root, "02")
	original := filepath.Join(shard, fmt.Sprintf("%x", OutputID{2}))
	fresh := filepath.Join(shard, fmt.Sprintf("%x", OutputID{2, 1}))
	if err := os.MkdirAll(shard, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(original, []byte("old"), 0o666); err != nil {
		t.Fatal(err)
	}

	err := CleanReuseMarkers(dir, false, func(path string, isDir bool) {
		if !isDir {
			return
		}
		switch path {
		case shard:
			// Repopulate the shard after enumeration, just before removal.
			if err := os.WriteFile(fresh, []byte("new"), 0o666); err != nil {
				t.Fatal(err)
			}
		case root:
			t.Errorf("reported removal of %s despite a nonempty shard", root)
		}
	})
	if err != nil {
		t.Errorf("CleanReuseMarkers with concurrent shard write: %v", err)
	}
	if _, err := os.Lstat(original); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("original marker not removed: %v", err)
	}
	if got, err := os.ReadFile(fresh); err != nil || string(got) != "new" {
		t.Errorf("new marker = %q, %v; want %q, nil", got, err, "new")
	}
}

func TestCleanReuseMarkersPreservesUnrelatedFiles(t *testing.T) {
	dir := t.TempDir()
	reuseDir := filepath.Join(dir, evictReuseDirName)

	var out00, out01, out02 OutputID
	out00[0], out00[HashSize-1] = 0x00, 0xaa
	out01[0], out01[HashSize-1] = 0x01, 0xbb
	out02[0], out02[HashSize-1] = 0x02, 0xcc

	valid00 := filepath.Join(reuseDir, "00", fmt.Sprintf("%x", out00))
	wrongShard00 := filepath.Join(reuseDir, "00", fmt.Sprintf("%x", out01))
	keep00 := filepath.Join(reuseDir, "00", "keep.txt")
	upper01 := filepath.Join(reuseDir, "01", strings.ToUpper(fmt.Sprintf("%x", out01)))
	valid02 := filepath.Join(reuseDir, "02", fmt.Sprintf("%x", out02))
	manifest := filepath.Join(reuseDir, "manifest.json")

	for _, p := range []string{valid00, wrongShard00, keep00, upper01, valid02, manifest} {
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}

	// Dry-run (-n) reports only recognized markers and empty marker dirs.
	var dry []string
	if err := CleanReuseMarkers(dir, true, func(path string, isDir bool) {
		dry = append(dry, path)
	}); err != nil {
		t.Fatalf("CleanReuseMarkers dry-run: %v", err)
	}
	wantDry := []string{valid00, valid02, filepath.Join(reuseDir, "02")}
	if strings.Join(dry, "|") != strings.Join(wantDry, "|") {
		t.Fatalf("dry-run targets = %v, want %v", dry, wantDry)
	}

	// Real run removes only valid markers and emptied shard 02.
	if err := CleanReuseMarkers(dir, false, nil); err != nil {
		t.Fatalf("CleanReuseMarkers: %v", err)
	}
	for _, removed := range wantDry {
		if _, err := os.Lstat(removed); !os.IsNotExist(err) {
			t.Fatalf("expected %s removed, err=%v", removed, err)
		}
	}
	for _, kept := range []string{wrongShard00, keep00, upper01, manifest, reuseDir} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("unrelated path %s was removed: %v", kept, err)
		}
	}

	// When reuse/ contains only valid markers, shard dir and reuse/ are both removed.
	onlyDir := t.TempDir()
	onlyMarker := filepath.Join(onlyDir, evictReuseDirName, "02", fmt.Sprintf("%x", out02))
	if err := os.MkdirAll(filepath.Dir(onlyMarker), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(onlyMarker, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := CleanReuseMarkers(onlyDir, false, nil); err != nil {
		t.Fatalf("CleanReuseMarkers only-markers: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(onlyDir, evictReuseDirName)); !os.IsNotExist(err) {
		t.Fatalf("expected empty reuse/ root removed, err=%v", err)
	}
}

// The clock hook runs after the existing payload or action has been read,
// but before its timestamp is refreshed. The two DiskCache values share only
// the on-disk lock, not putRW. No goroutine or sleep is needed.
func TestEvictFirstSweepCoordinatesWithCacheIO(t *testing.T) {
	for _, op := range []string{"put", "optional", "get"} {
		t.Run(op, func(t *testing.T) {
			dir := t.TempDir()
			requireEvictLockSupport(t, dir)
			actor, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			sweeper, err := Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Unix(1_700_000_000, 0)
			old := now.Add(-48 * time.Hour)
			actor.now = func() time.Time { return old }
			sweeper.now = func() time.Time { return now }
			payload := bytes.Repeat([]byte("g"), 8192)
			seedID := ActionID(dummyID(210))
			out, _, err := actor.Put(seedID, bytes.NewReader(payload))
			if err != nil {
				t.Fatal(err)
			}
			setEntryTimes(t, actor, seedID, out, old)
			// Only the isolated fixture is quiescent here. Restore the initial
			// no-lock-file state; production must never remove a live lock file.
			lockPath := filepath.Join(dir, evictLockFileName)
			if err := os.Remove(lockPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if _, err := os.Lstat(lockPath); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("expected absent lock before I/O: %v", err)
			}
			policy := EvictPolicy{
				SoftBudgetBytes:   1024,
				OneUseGrace:       time.Hour,
				MixedVersionGrace: time.Hour,
			}
			// Keep actor eviction disabled throughout. Only the sweep explicitly
			// requests eviction, after the actor enters the critical section.
			swept := false
			actor.now = func() time.Time {
				if !swept {
					swept = true
					if actor.evict.putRW.TryLock() {
						actor.evict.putRW.Unlock()
						t.Fatal("local sweep lock was available during I/O")
					}
					res, err := sweeper.Evict(policy)
					if err != nil || res.Triggered || res.SkippedReason != "lock-busy" {
						t.Fatalf("first sweep during %s = %+v, %v; want lock-busy", op, res, err)
					}
				}
				return now
			}
			id := seedID
			if op != "get" {
				id = ActionID(dummyID(211))
				put := actor.Put
				if op == "optional" {
					actor.freeSpace.availableFn = func(string) (uint64, bool) { return 1 << 40, true }
					put = actor.PutOptional
				}
				got, _, err := put(id, bytes.NewReader(payload))
				if err != nil || got != out {
					t.Fatalf("Put = %x, %v; want %x", got, err, out)
				}
				if !swept {
					t.Fatal("sweep hook did not run during Put")
				}
				info, err := os.Stat(actor.fileName(out, "d"))
				if err != nil || !info.ModTime().Equal(now) {
					t.Fatalf("payload timestamp before Get: %v, %v", info, err)
				}
			}
			ent, err := actor.Get(id)
			if err != nil || ent.OutputID != out {
				t.Fatalf("Get = %+v, %v; want output %x", ent, err, out)
			}
			if !swept {
				t.Fatal("sweep hook did not run")
			}
			got, err := os.ReadFile(actor.fileName(out, "d"))
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("payload after I/O = %d bytes, %v", len(got), err)
			}
			for _, path := range []string{actor.fileName(id, "a"), actor.fileName(out, "d")} {
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if !info.ModTime().Equal(now) {
					t.Fatalf("%s mtime = %v, want %v", path, info.ModTime(), now)
				}
			}
			// Positive control: once I/O returns, the same cache can sweep.
			sweeper.now = func() time.Time { return now.Add(48 * time.Hour) }
			res, err := sweeper.Evict(policy)
			if err != nil || !res.Triggered || res.ReclaimedOutputs != 1 {
				t.Fatalf("sweep after %s = %+v, %v; want one reclaimed output", op, res, err)
			}
			if _, err := actor.Get(id); err == nil {
				t.Fatal("Get succeeded after eviction")
			}
		})
	}
}

func TestReuseCleanupSkipsSymlinkRoot(t *testing.T) {
	testenv.MustHaveSymlink(t)
	dir := t.TempDir()
	c, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	var out OutputID
	out[0] = 0x02
	marker := filepath.Join(other, "02", fmt.Sprintf("%x", out))
	if err := os.Mkdir(filepath.Dir(marker), 0o777); err != nil {
		t.Fatal(err)
	}
	want := []byte("preserve")
	if err := os.WriteFile(marker, want, 0o666); err != nil {
		t.Fatal(err)
	}
	old := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(marker, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, evictReuseDirName)); err != nil {
		t.Fatal(err)
	}
	cutoff := old.Add(time.Hour)
	if err := CleanReuseMarkers(dir, false, func(path string, isDir bool) {
		t.Fatalf("unexpected cleanup target: %s", path)
	}); err != nil {
		t.Fatal(err)
	}
	c.pruneOrphanReuseMarkers(cutoff)
	if n := c.pruneStaleReuseMarkers(nil, cutoff, time.Time{}, false); n != 0 {
		t.Fatalf("pruned %d markers through an unrecognized root", n)
	}
	c.removeReuseMarker(out)
	got, err := os.ReadFile(marker)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("marker changed: %q, %v", got, err)
	}
}

func TestReusePruneRequiresCanonicalMarker(t *testing.T) {
	for _, mode := range []string{"orphan", "stale"} {
		t.Run(mode, func(t *testing.T) {
			c, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			out := OutputID{0x02, 0xab}
			valid := c.reuseMarkerPath(out)
			wrong := filepath.Join(c.dir, evictReuseDirName, "03", filepath.Base(valid))
			upper := filepath.Join(filepath.Dir(valid), strings.ToUpper(filepath.Base(valid)))
			old := time.Unix(1_700_000_000, 0)
			for _, path := range []string{valid, wrong, upper} {
				if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, nil, 0o666); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			}
			// On case-insensitive filesystems the uppercase name aliases valid.
			entries, err := os.ReadDir(filepath.Dir(valid))
			if err != nil {
				t.Fatal(err)
			}
			cutoff := old.Add(time.Hour)
			if mode == "orphan" {
				c.pruneOrphanReuseMarkers(cutoff)
			} else if n := c.pruneStaleReuseMarkers(nil, cutoff, time.Time{}, false); n != 1 {
				t.Errorf("removed %d markers, want one", n)
			}
			if _, err := os.Lstat(valid); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("canonical marker still present: %v", err)
			}
			if _, err := os.Lstat(wrong); err != nil {
				t.Errorf("misplaced marker lost: %v", err)
			}
			if len(entries) == 2 {
				if _, err := os.Lstat(upper); err != nil {
					t.Errorf("uppercase marker lost: %v", err)
				}
			}
		})
	}
}

func TestCleanReuseAlreadyEmpty(t *testing.T) {
	for _, name := range []string{"root", "shard"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			root := filepath.Join(dir, evictReuseDirName)
			path := root
			if name == "shard" {
				path = filepath.Join(root, "00")
			}
			if err := os.MkdirAll(path, 0o777); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := CleanReuseMarkers(dir, false, nil); err != nil {
					t.Fatal(err)
				}
				if _, err := os.Lstat(root); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("expected empty root removed: %v", err)
				}
			}
		})
	}
}

func TestEvictRewriteMissingExecutableDirectory(t *testing.T) {
	c, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("tool")
	out, _, err := c.PutExecutable(ActionID(dummyID(220)), "tool", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	dir := c.fileName(out, "d")
	path := filepath.Join(dir, "tool")
	orig := chtimesFunc
	defer func() { chtimesFunc = orig }()
	removed := false
	chtimesFunc = func(name string, atime, mtime time.Time) error {
		if name == path && !removed {
			removed = true
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(dir); err != nil {
				t.Fatal(err)
			}
		}
		return orig(name, atime, mtime)
	}
	id := ActionID(dummyID(221))
	if _, _, err := c.PutExecutable(id, "tool", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if !removed || err != nil || !bytes.Equal(got, data) {
		t.Fatalf("removed=%v, payload=%q, err=%v", removed, got, err)
	}
	if ent, err := c.Get(id); err != nil || ent.OutputID != out {
		t.Fatalf("Get = %+v, %v", ent, err)
	}
}

func TestCleanReuseMarkerDirectoryReplacement(t *testing.T) {
	testenv.MustHaveSymlink(t)
	if runtime.GOOS == "js" || runtime.GOOS == "windows" {
		t.Skip("requires renaming an open directory with a stable directory handle")
	}
	dir, other := t.TempDir(), t.TempDir()
	root := filepath.Join(dir, evictReuseDirName)
	name := fmt.Sprintf("%x", OutputID{2})
	for _, base := range []string{root, other} {
		shard := filepath.Join(base, "02")
		if err := os.MkdirAll(shard, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(shard, name), []byte("keep"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	moved := filepath.Join(dir, "moved")
	err := CleanReuseMarkers(dir, false, func(path string, isDir bool) {
		if !isDir {
			if err := os.Rename(root, moved); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, root); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(moved, "02", name)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("original marker not removed: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(other, "02", name)); err != nil || string(got) != "keep" {
		t.Fatalf("replacement target = %q, %v", got, err)
	}
	if info, err := os.Lstat(root); err != nil || info.Mode()&fs.ModeSymlink == 0 {
		t.Fatalf("replacement symlink missing: %v", err)
	}
}

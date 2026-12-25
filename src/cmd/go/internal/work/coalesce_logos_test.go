// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build darwin || dragonfly || freebsd || illumos || linux || netbsd || openbsd || windows

package work

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/lockedfile"
)

func TestArchiveLockFullKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "00"), 0o700); err != nil {
		t.Fatal(err)
	}
	var id cache.ActionID
	claim := func(id cache.ActionID) func() {
		t.Helper()
		release, err := lockArchive(t.Context(), dir, id, time.Now())
		if err != nil || release == nil {
			t.Fatalf("could not claim %x: %v", id, err)
		}
		return release
	}
	release := claim(id)
	if second, err := lockArchive(t.Context(), dir, id, time.Now()); err != nil || second != nil {
		t.Fatalf("expired waiter acquired ownership or failed: %v", err)
	}
	other := id
	other[len(other)-1] = 1
	claim(other)()
	release()
	claim(id)()
	if entries, err := os.ReadDir(filepath.Join(dir, "00")); err != nil || len(entries) != 0 {
		t.Fatalf("after release: %v, %v", entries, err)
	}
}

func TestArchiveLockCancelWait(t *testing.T) {
	name := filepath.Join(t.TempDir(), "claim")
	owner, err := lockedfile.Edit(name)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	waiter, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer waiter.Close()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if owned, err := waitArchiveLock(ctx, waiter, time.Now().Add(time.Second)); owned || !errors.Is(err, context.Canceled) {
		t.Fatalf("wait on lockedfile.Edit: owned = %v, err = %v", owned, err)
	}
}

func TestArchiveLockStaleInodeReopen(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "00"), 0o700); err != nil {
		t.Fatal(err)
	}
	var id cache.ActionID
	name := filepath.Join(dir, "00", fmt.Sprintf("build-%x-a", id))
	owner, err := openArchiveClaim(name)
	if err != nil {
		t.Fatal(err)
	}
	if owned, err := waitArchiveLock(t.Context(), owner, time.Now().Add(5*time.Second)); !owned || err != nil {
		_ = owner.Close()
		t.Fatalf("claim owner lock: owned=%v err=%v", owned, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type lockResult struct {
		release func()
		err     error
	}
	resultCh := make(chan lockResult, 1)
	go func() {
		release, err := lockArchive(ctx, dir, id, time.Now().Add(30*time.Second))
		resultCh <- lockResult{release: release, err: err}
	}()
	drain := func() lockResult {
		select {
		case result := <-resultCh:
			return result
		case <-time.After(5 * time.Second):
			return lockResult{}
		}
	}
	// Barrier: wait until the waiter is blocked in waitArchiveLock on
	// owner's inode. Owner still holds the lock, so the waiter cannot
	// yet have passed the SameFile check.
	buf := make([]byte, 4096)
	barrierDeadline := time.Now().Add(10 * time.Second)
	for {
		n := runtime.Stack(buf, true)
		if n == len(buf) {
			buf = make([]byte, len(buf)*2)
			continue
		}
		if bytes.Contains(buf[:n], []byte("waitArchiveLock")) {
			break
		}
		if time.Now().After(barrierDeadline) {
			cancel()
			result := drain()
			unlockArchive(owner)
			_ = owner.Close()
			t.Fatalf("waiter did not reach waitArchiveLock: owned=%v err=%v", result.release != nil, result.err)
		}
		runtime.Gosched()
	}
	if err := removeArchiveClaim(name); err != nil {
		cancel()
		drain()
		unlockArchive(owner)
		_ = owner.Close()
		t.Fatalf("remove claim file: %v", err)
	}
	unlockArchive(owner)
	_ = owner.Close()
	select {
	case result := <-resultCh:
		if result.err != nil || result.release == nil {
			t.Fatalf("stale-inode waiter did not reopen claim: owned=%v err=%v", result.release != nil, result.err)
		}
		result.release()
	case <-time.After(10 * time.Second):
		cancel()
		result := drain()
		t.Fatalf("stale-inode waiter did not return after cancel: owned=%v err=%v", result.release != nil, result.err)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "00")); err != nil || len(entries) != 0 {
		t.Fatalf("after release: %v, %v", entries, err)
	}
}

func TestArchiveLockConcurrentMutualExclusion(t *testing.T) {
	dir := t.TempDir()
	var id cache.ActionID
	const workers = 8
	var active atomic.Int32
	var maxActive atomic.Int32
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := lockArchive(t.Context(), dir, id, time.Now().Add(15*time.Second))
			if err != nil || release == nil {
				errCh <- fmt.Errorf("lockArchive: owned=%v err=%v", release != nil, err)
				return
			}
			cur := active.Add(1)
			for {
				prev := maxActive.Load()
				if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond)
			active.Add(-1)
			release()
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	if got := maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent lock owners = %d, want 1", got)
	}
	claims, err := filepath.Glob(filepath.Join(dir, "??", "build-*-a"))
	if err != nil || len(claims) != 0 {
		t.Fatalf("leftover claims after concurrent release: %v, %v", claims, err)
	}
}

func TestArchiveLockCreatesClaimDir(t *testing.T) {
	dir := t.TempDir()
	var id cache.ActionID
	release, err := lockArchive(t.Context(), dir, id, time.Now().Add(5*time.Second))
	if err != nil || release == nil {
		t.Fatalf("claim in missing subdir: owned=%v err=%v", release != nil, err)
	}
	release()
	claims, err := filepath.Glob(filepath.Join(dir, "??", "build-*-a"))
	if err != nil || len(claims) != 0 {
		t.Fatalf("after release: %v, %v", claims, err)
	}
}

func coalesceTestAction() *Action {
	return &Action{
		Mode:          "build",
		Package:       &load.Package{},
		inputSnapshot: &inputSnapshot{},
	}
}

func TestOrdinaryArchiveExclusions(t *testing.T) {
	t.Setenv("GOSSAFUNC", "")
	t.Setenv("GOCOMPILEDEBUG", "")
	if !ordinaryArchive(coalesceTestAction()) {
		t.Fatal("valid action is not an ordinary archive")
	}
	tests := []struct {
		name   string
		mutate func(t *testing.T, a *Action)
	}{
		{"vet mode", func(_ *testing.T, a *Action) { a.Mode = "vet" }},
		{"needVet", func(_ *testing.T, a *Action) { a.needVet = true }},
		{"nil snapshot", func(_ *testing.T, a *Action) { a.inputSnapshot = nil }},
		{"cgo", func(_ *testing.T, a *Action) { a.Package.CgoFiles = []string{"c.go"} }},
		{"swig", func(_ *testing.T, a *Action) { a.Package.SwigFiles = []string{"x.swig"} }},
		{"cover", func(_ *testing.T, a *Action) { a.Package.Internal.Cover.Mode = "atomic" }},
		{"gcflags", func(_ *testing.T, a *Action) { a.Package.Internal.Gcflags = []string{"-N"} }},
		{"GOSSAFUNC", func(t *testing.T, _ *Action) { t.Setenv("GOSSAFUNC", "F") }},
		{"GOCOMPILEDEBUG", func(t *testing.T, _ *Action) { t.Setenv("GOCOMPILEDEBUG", "1") }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a := coalesceTestAction()
			tc.mutate(t, a)
			if ordinaryArchive(a) {
				t.Errorf("ordinaryArchive = true, want false after flipping %s", tc.name)
			}
		})
	}
}

func TestLocalArchiveCacheExclusions(t *testing.T) {
	t.Setenv("GOSSAFUNC", "")
	t.Setenv("GOCOMPILEDEBUG", "")
	savedVerifyMode := verifyMode
	t.Cleanup(func() {
		checkVerifyMode = sync.Once{}
		verifyMode = savedVerifyMode
	})
	checkVerifyMode = sync.Once{}
	verifyMode = false
	dc, ok := cache.Default().(*cache.DiskCache)
	if !ok {
		t.Skip("default cache is not a DiskCache")
	}
	if _, err := dc.Get(cache.ActionID{}); errors.Is(err, cache.ErrVerifyMode) {
		t.Skip("default cache is in verify mode")
	}
	savedA, savedN, savedToolchain := cfg.BuildA, cfg.BuildN, cfg.BuildToolchainName
	t.Cleanup(func() {
		cfg.BuildA, cfg.BuildN, cfg.BuildToolchainName = savedA, savedN, savedToolchain
	})
	reset := func() {
		cfg.BuildA, cfg.BuildN, cfg.BuildToolchainName = false, false, "gc"
	}
	reset()
	if localArchiveCache(&Builder{}, coalesceTestAction()) == nil {
		t.Fatal("valid action does not use the local archive cache")
	}
	tests := []struct {
		name   string
		mutate func(b *Builder, a *Action)
	}{
		{"forced -a", func(_ *Builder, _ *Action) { cfg.BuildA = true }},
		{"-n", func(_ *Builder, _ *Action) { cfg.BuildN = true }},
		{"non-gc toolchain", func(_ *Builder, _ *Action) { cfg.BuildToolchainName = "gccgo" }},
		{"cmd list", func(b *Builder, _ *Action) { b.IsCmdList = true }},
		{"need export", func(b *Builder, _ *Action) { b.NeedExport = true }},
		{"need compiled files", func(b *Builder, _ *Action) { b.NeedCompiledGoFiles = true }},
		{"logos eject", func(_ *Builder, a *Action) { a.Package.Internal.LogosEject = true }},
		{"logos next", func(_ *Builder, a *Action) { a.Package.Internal.LogosNext = true }},
		{"cgo package", func(_ *Builder, a *Action) { a.Package.CgoFiles = []string{"c.go"} }},
		{"vet mode", func(_ *Builder, a *Action) { a.Mode = "vet" }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			reset()
			b := &Builder{}
			a := coalesceTestAction()
			tc.mutate(b, a)
			if got := localArchiveCache(b, a); got != nil {
				t.Errorf("localArchiveCache = %v, want nil after flipping %s", got, tc.name)
			}
		})
	}
}

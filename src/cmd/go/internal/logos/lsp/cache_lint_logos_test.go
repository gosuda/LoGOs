// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

func TestToolchainLRUCacheRetainsMultiplePackagesAndEvictsOldest(t *testing.T) {
	var loads atomic.Int32
	tc := &toolchain{
		loadHook: func(_ context.Context, dir string, _ map[string][]byte) (*listRun, error) {
			loads.Add(1)
			return &listRun{
				pkgs:  []compiledPkg{{Dir: dir}},
				diags: map[string][]Diagnostic{dir: {{RuleID: "test::" + filepath.Base(dir), File: filepath.Join(dir, "x.lgo")}}},
			}, nil
		},
	}

	ctx := t.Context()
	root := t.TempDir()
	dirs := make([]string, maxToolchainRuns+1)
	for i := range dirs {
		dirs[i] = filepath.Join(root, "p"+strconv.Itoa(i))
	}

	for i := range maxToolchainRuns {
		diags, err := tc.Diagnose(ctx, dirs[i], nil)
		if err != nil {
			t.Fatalf("Diagnose(%s): %v", dirs[i], err)
		}
		if len(diags) != 1 {
			t.Fatalf("Diagnose(%s) = %+v, want 1 diagnostic", dirs[i], diags)
		}
	}
	if got := loads.Load(); got != maxToolchainRuns {
		t.Fatalf("loads after filling %d dirs = %d, want %d", maxToolchainRuns, got, maxToolchainRuns)
	}

	// Touch dirs[0] so it moves to MRU; dirs[1] becomes the LRU entry.
	for round := range 3 {
		if _, err := tc.Diagnose(ctx, dirs[0], nil); err != nil {
			t.Fatalf("round %d Diagnose(dirs[0]): %v", round, err)
		}
		if _, err := tc.Diagnose(ctx, dirs[maxToolchainRuns-1], nil); err != nil {
			t.Fatalf("round %d Diagnose(last): %v", round, err)
		}
	}
	if got := loads.Load(); got != maxToolchainRuns {
		t.Fatalf("alternating across cached packages triggered extra load: got %d, want %d", got, maxToolchainRuns)
	}

	// Inserting entry maxToolchainRuns+1 evicts dirs[1], while dirs[0] stays cached.
	if _, err := tc.Diagnose(ctx, dirs[maxToolchainRuns], nil); err != nil {
		t.Fatalf("Diagnose(overflow): %v", err)
	}
	if got := loads.Load(); got != maxToolchainRuns+1 {
		t.Fatalf("loads after overflow insert = %d, want %d", got, maxToolchainRuns+1)
	}

	if _, err := tc.Diagnose(ctx, dirs[0], nil); err != nil {
		t.Fatalf("Diagnose(promoted dirs[0]): %v", err)
	}
	if got := loads.Load(); got != maxToolchainRuns+1 {
		t.Fatalf("MRU-promoted dirs[0] missed cache: loads = %d, want %d", got, maxToolchainRuns+1)
	}

	if _, err := tc.Diagnose(ctx, dirs[1], nil); err != nil {
		t.Fatalf("Diagnose(evicted dirs[1]): %v", err)
	}
	if got := loads.Load(); got != maxToolchainRuns+2 {
		t.Fatalf("LRU-evicted dirs[1] did not reload: loads = %d, want %d", got, maxToolchainRuns+2)
	}
}

func TestToolchainSingleflightCoalescesAndIsolatesCancellation(t *testing.T) {
	t.Run("coalesces concurrent callers and survives partial cancellation", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var loads atomic.Int32
		tc := &toolchain{
			loadHook: func(ctx context.Context, dir string, _ map[string][]byte) (*listRun, error) {
				if loads.Add(1) == 1 {
					close(started)
				}
				select {
				case <-release:
					return &listRun{pkgs: []compiledPkg{{Dir: dir}}}, nil
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			},
		}

		dir := filepath.Join(t.TempDir(), "pkg")
		cancelOne, cancelFn := context.WithCancel(t.Context())
		defer cancelFn()

		var wg sync.WaitGroup
		errs := make([]error, 4)
		wg.Add(4)
		go func() {
			defer wg.Done()
			_, errs[0] = tc.Diagnose(cancelOne, dir, nil)
		}()
		<-started
		for i := 1; i < 4; i++ {
			go func(idx int) {
				defer wg.Done()
				_, errs[idx] = tc.Diagnose(t.Context(), dir, nil)
			}(i)
		}

		cancelFn()
		close(release)
		wg.Wait()

		if errs[0] == nil {
			t.Fatal("canceled waiter returned nil error")
		}
		for i := 1; i < 4; i++ {
			if errs[i] != nil {
				t.Errorf("live waiter %d failed after peer cancellation: %v", i, errs[i])
			}
		}
		if got := loads.Load(); got != 1 {
			t.Errorf("loads = %d, want 1 shared execution", got)
		}
	})

	t.Run("cancels inflight load when all waiters cancel", func(t *testing.T) {
		started := make(chan struct{})
		canceled := make(chan struct{})
		tc := &toolchain{
			loadHook: func(ctx context.Context, _ string, _ map[string][]byte) (*listRun, error) {
				close(started)
				<-ctx.Done()
				close(canceled)
				return nil, ctx.Err()
			},
		}

		ctx1, cancel1 := context.WithCancel(t.Context())
		ctx2, cancel2 := context.WithCancel(t.Context())
		dir := filepath.Join(t.TempDir(), "pkg")

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = tc.Lower(ctx1, dir, nil)
		}()
		<-started
		go func() {
			defer wg.Done()
			_, _ = tc.Hints(ctx2, dir, nil)
		}()

		cancel1()
		cancel2()
		<-canceled
		wg.Wait()
	})

	t.Run("DiskChanged drops stale inflight run from cache", func(t *testing.T) {
		started := make(chan struct{})
		release := make(chan struct{})
		var loads atomic.Int32
		tc := &toolchain{
			loadHook: func(_ context.Context, dir string, _ map[string][]byte) (*listRun, error) {
				if loads.Add(1) == 1 {
					close(started)
					<-release
				}
				return &listRun{pkgs: []compiledPkg{{Dir: dir}}}, nil
			},
		}

		dir := filepath.Join(t.TempDir(), "pkg")
		done := make(chan error, 1)
		go func() {
			_, err := tc.Diagnose(t.Context(), dir, nil)
			done <- err
		}()
		<-started
		tc.DiskChanged()
		close(release)
		if err := <-done; err != nil {
			t.Fatalf("inflight Diagnose failed: %v", err)
		}
		if _, err := tc.Diagnose(t.Context(), dir, nil); err != nil {
			t.Fatalf("post-DiskChanged Diagnose failed: %v", err)
		}
		if got := loads.Load(); got != 2 {
			t.Fatalf("loads = %d, want 2 after DiskChanged invalidated inflight generation", got)
		}
	})
}

func TestToolchainSurfacesGoAndPedanticLintDiagnostics(t *testing.T) {
	root, tc := realWorkspace(t)
	plainDir := filepath.Join(root, "gomod", "plain")
	plainFile := filepath.Join(plainDir, "p.go")

	goSrc := `package plain

import (
	"sync/atomic"
	"unsafe"
)

type Counter struct {
	n int64
}

func (c *Counter) Inc() int64 {
	_ = unsafe.Sizeof(0)
	return atomic.AddInt64(&c.n, 1)
}
`
	if err := os.WriteFile(plainFile, []byte(goSrc), 0o666); err != nil {
		t.Fatal(err)
	}
	tc.DiskChanged()

	diags, err := tc.Diagnose(t.Context(), plainDir, nil)
	if err != nil {
		t.Fatalf("Diagnose Go package: %v", err)
	}
	hasRule := func(list []Diagnostic, rule string) bool {
		return slices.ContainsFunc(list, func(d Diagnostic) bool { return d.RuleID == rule })
	}
	if !hasRule(diags, "portability::atomic_plain_int64") {
		t.Errorf("default Go diagnostics %+v lack portability::atomic_plain_int64", diags)
	}
	if hasRule(diags, "pedantic::unsafe_outside_unsafe_file") {
		t.Errorf("default Go diagnostics %+v unexpectedly reported pedantic rule", diags)
	}

	pedanticTC := newToolchain(tc.exe)
	pedanticTC.pedantic = "--pedantic"
	pDiags, err := pedanticTC.Diagnose(t.Context(), plainDir, nil)
	if err != nil {
		t.Fatalf("Diagnose Go package with --pedantic: %v", err)
	}
	if !hasRule(pDiags, "portability::atomic_plain_int64") {
		t.Errorf("pedantic Go diagnostics %+v lack portability::atomic_plain_int64", pDiags)
	}
	if !hasRule(pDiags, "pedantic::unsafe_outside_unsafe_file") {
		t.Errorf("pedantic Go diagnostics %+v lack pedantic::unsafe_outside_unsafe_file", pDiags)
	}
}

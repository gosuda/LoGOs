// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"internal/testenv"
	"testing"
)

func TestPackageIndexAndMemoization(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	src := `package p

import (
	"fmt"
	_ "unsafe"
)

//go:linkname localFn runtime.nanotime
func localFn() int64

//logos:sizeof T
const sz = 8

type T struct {
	x int64
}

func greet(s string) string {
	return fmt.Sprintf("%s", s)
}
`
	in := check(t, KindGo, "p_unsafe.go", src)
	_ = Run(in)

	if in.pkgDirs == nil {
		t.Fatal("expected Input.pkgDirs to be memoized during Run")
	}
	if in.locks == nil {
		t.Fatal("expected Input.locks to be memoized across lock rules during Run")
	}
	if in.idx == nil {
		t.Fatal("expected Input.idx to be memoized during Run")
	}
	firstLocks := in.locks
	firstDirs := in.pkgDirs
	firstIdx := in.idx

	if !firstIdx.hasSyntaxImport("unsafe") {
		t.Fatal("expected syntax import of unsafe")
	}
	if !firstIdx.hasDirectImport("fmt") || !firstIdx.hasImportInGraph("fmt") {
		t.Fatal("expected fmt in direct and transitive import sets")
	}
	if firstIdx.hasDirectImport("sync/atomic") {
		t.Fatal("unexpected sync/atomic in direct imports")
	}
	if len(firstIdx.filesWithLinkname) != 1 {
		t.Fatalf("filesWithLinkname = %d, want 1", len(firstIdx.filesWithLinkname))
	}

	for _, wantTrue := range []string{
		"pedantic::unsafe_outside_unsafe_file",
		"correctness::arena_pointer_escape",
		"correctness::linkname_mismatch",
		"slop::printf_format",
	} {
		if !firstIdx.mayMatch(wantTrue) {
			t.Errorf("mayMatch(%q) = false, want true", wantTrue)
		}
	}
	for _, wantFalse := range []string{
		"portability::atomic_plain_int64",
		"concurrency::reentrant_withlock_deadlock",
		"correctness::withlock_leak",
	} {
		if firstIdx.mayMatch(wantFalse) {
			t.Errorf("mayMatch(%q) = true, want false", wantFalse)
		}
	}

	if got := scanDirectives(in); got != firstDirs {
		t.Fatal("expected scanDirectives after Run to reuse memoized directives")
	}
	p2 := &Pass{Pkg: in.Pkg, Info: in.Info, Files: in.Files, Kind: in.Kind, in: in}
	if got := cachedLocks(p2); got != firstLocks {
		t.Fatal("expected cachedLocks on sibling Pass to reuse Input.locks")
	}

	_ = Run(in)
	if in.locks == firstLocks || in.pkgDirs == firstDirs || in.idx == firstIdx {
		t.Fatal("expected second Run(in) to refresh per-run memoized caches")
	}
}

func TestPackageIndexLeafAndNilFallback(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	leaf := check(t, KindGo, "leaf.go", "package p\n\nfunc add(a, b int) int { return a + b }\n")
	idx := leaf.index()
	for _, ruleID := range []string{
		"portability::atomic_plain_int64",
		"perf::time_after_in_loop",
		"pedantic::unsafe_outside_unsafe_file",
		"correctness::arena_pointer_escape",
		"correctness::linkname_mismatch",
		"slop::printf_format",
		"concurrency::reentrant_withlock_deadlock",
		"correctness::withlock_leak",
	} {
		if idx.mayMatch(ruleID) {
			t.Errorf("leaf package mayMatch(%q) = true, want false", ruleID)
		}
	}

	nilIn := &Input{}
	nilIdx := nilIn.index()
	if !nilIdx.hasDirectImport("time") || !nilIdx.hasImportInGraph("fmt") || !nilIdx.hasImportedLockFacts {
		t.Fatal("expected nil-Pkg fallback to stay conservative")
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package modload

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestLogosCandidatesModuleUnit proves the import trigger counts modules,
// not directories: two LoGOs-only directories of one dependency module are
// one candidate, while directories of two modules are two.
func TestLogosCandidatesModuleUnit(t *testing.T) {
	var one logosCandidates
	one.add("example.com/m", "/m/a")
	one.add("example.com/m", "/m/b")
	if _, ok := one.single(); !ok {
		t.Errorf("single() with two directories of one module = false, want true")
	}

	var two logosCandidates
	two.add("example.com/m", "/m/a")
	two.add("example.com/n", "/n/b")
	if _, ok := two.single(); ok {
		t.Errorf("single() with two modules = true, want false")
	}
}

// TestMemberSubPatternPartialComponent proves the member-rooted form of
// a workspace wildcard keeps the shape of the original prefix: when ...
// starts inside a path component, the member pattern ends in ... so it
// still matches cmdtool for ./cmd..., instead of narrowing to cmd/... .
func TestMemberSubPatternPartialComponent(t *testing.T) {
	mr := filepath.ToSlash(filepath.Join(string(filepath.Separator), "w", "l"))
	got, ok := memberSubPattern(nil, "./cmd", "", mr, filepath.Dir(mr))
	if !ok {
		t.Fatalf("memberSubPattern(./cmd...) = false, want true")
	}
	if !strings.HasSuffix(got, "/cmd...") || strings.HasSuffix(got, "/cmd/...") {
		t.Errorf("memberSubPattern(./cmd...) = %q, want a pattern ending in /cmd...", got)
	}
	slashed, ok := memberSubPattern(nil, "./cmd/", "", mr, filepath.Dir(mr))
	if !ok {
		t.Fatalf("memberSubPattern(./cmd/...) = false, want true")
	}
	if !strings.HasSuffix(slashed, "/cmd/...") {
		t.Errorf("memberSubPattern(./cmd/...) = %q, want a pattern ending in /cmd/...", slashed)
	}
}

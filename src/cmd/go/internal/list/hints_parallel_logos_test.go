// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !js && !wasip1

package list

import (
	"bytes"
	"path/filepath"
	"testing"

	"cmd/go/internal/load"
)

func TestLogosRebaseLineDirectivesFastPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "pkg")
	plain := bytes.Repeat([]byte("package pkg\n\nfunc Add(a, b int) int { return a + b }\n"), 16)
	if allocs := testing.AllocsPerRun(100, func() {
		got := logosRebaseLineDirectives(plain, dir, "math.lgo")
		if len(got) != len(plain) {
			t.Fatal("unexpected length change")
		}
	}); allocs != 0 {
		t.Fatalf("logosRebaseLineDirectives fast path allocated %.1f objects/op, want 0", allocs)
	}

	withDirective := []byte("package pkg\n//line math.lgo:12:4\nfunc Add(a, b int) int { return a + b }\n")
	rebased := logosRebaseLineDirectives(withDirective, dir, "math.lgo")
	wantSub := "//line " + filepath.Join(dir, "math.lgo") + ":12:4"
	if !bytes.Contains(rebased, []byte(wantSub)) {
		t.Fatalf("rebased output missing %q:\n%s", wantSub, rebased)
	}
}

func TestLogosPackageExportForImportIsolatesTestVariants(t *testing.T) {
	oldExports := exportsOf
	oldNative := logosNativeExports
	t.Cleanup(func() {
		exportsOf = oldExports
		logosNativeExports = oldNative
	})

	prodDep := &load.Package{
		PackagePublic: load.PackagePublic{ImportPath: "example.com/sdk", Export: "/cache/prod_lowered.a"},
	}
	testVariantDep := &load.Package{
		PackagePublic: load.PackagePublic{ImportPath: "example.com/sdk", ForTest: "example.com/app", Export: "/cache/test_lowered.a"},
	}
	logosNativeExports = map[*load.Package]string{
		prodDep:        "/cache/prod_native.a",
		testVariantDep: "/cache/test_native.a",
	}
	exportsOf = map[string]string{
		"example.com/sdk": "/cache/prod_native.a",
	}

	prodConsumer := &load.Package{
		PackagePublic: load.PackagePublic{Imports: []string{"example.com/sdk"}},
		Internal:      load.PackageInternal{Imports: []*load.Package{prodDep}},
	}
	testConsumer := &load.Package{
		PackagePublic: load.PackagePublic{Imports: []string{"example.com/sdk"}, ForTest: "example.com/app"},
		Internal:      load.PackageInternal{Imports: []*load.Package{testVariantDep}},
	}

	if got := logosPackageExportForImport(prodConsumer, "example.com/sdk"); got != "/cache/prod_native.a" {
		t.Fatalf("prodConsumer export = %q, want /cache/prod_native.a", got)
	}
	if got := logosPackageExportForImport(testConsumer, "example.com/sdk"); got != "/cache/test_native.a" {
		t.Fatalf("testConsumer export = %q, want /cache/test_native.a", got)
	}
	if exportsOf["example.com/sdk"] != "/cache/prod_native.a" {
		t.Fatalf("exportsOf was mutated to %q", exportsOf["example.com/sdk"])
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"cmd/go/internal/logos/settings"
)

func TestWorkspaceToolchainRelativeRoot(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "src")
	sibling := filepath.Join(base, "src-extra")
	for _, root := range []string{src, sibling} {
		if err := os.Mkdir(root, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "a.lgo"), []byte("package p\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "logos.toml"), []byte("[build]\ncgo = \"allow\"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	workFile := filepath.Join(base, "go.work")
	if err := os.WriteFile(workFile, []byte("go 1.23\n\nuse (\n\t./src\n\t./src-extra\n)\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	roots := workspaceMemberRoots(workFile)
	if len(roots) != 2 {
		t.Fatalf("workspaceMemberRoots(%q) = %q, want two members", workFile, roots)
	}

	cgo := func(members ...string) any {
		t.Helper()
		f := settings.CommandLine
		f.Logos, f.GOROOTSrc, f.Roots = true, src, members
		s, err := settings.Load("", f)
		if err != nil {
			t.Fatalf("settings.Load with GOROOT/src %q and roots %q: %v", src, members, err)
		}
		return s.Cgo
	}
	canonical := cgo(src)
	ordinary := cgo(sibling)
	if reflect.DeepEqual(canonical, ordinary) {
		t.Fatalf("toolchain and ordinary sibling selected the same cgo policy: %+v", canonical)
	}
	if got := cgo(roots[0]); !reflect.DeepEqual(got, canonical) {
		t.Errorf("cgo for %q = %+v, want canonical toolchain policy %+v", roots[0], got, canonical)
	}
	if got := cgo(roots[1]); !reflect.DeepEqual(got, ordinary) {
		t.Errorf("cgo for %q = %+v, want ordinary sibling policy %+v", roots[1], got, ordinary)
	}
	if got := cgo(roots...); !reflect.DeepEqual(got, ordinary) {
		t.Errorf("cgo for %q = %+v, want ordinary sibling policy %+v", roots, got, ordinary)
	}
}

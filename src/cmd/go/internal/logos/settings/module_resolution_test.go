// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package settings

import (
	"internal/testenv"
	"os"
	"path/filepath"
	"testing"
)

func writeModuleFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func TestModuleRootParentIdentity(t *testing.T) {
	for _, tt := range []struct {
		name        string
		parentFirst bool
	}{
		{name: "rootFirst"},
		{name: "parentFirst", parentFirst: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			testenv.MustHaveSymlink(t)
			base := t.TempDir()
			physical := filepath.Join(base, "real", "mod")
			writeModuleFile(t, filepath.Join(physical, "logos.toml"), "[build]\narena = maybe\n")
			if err := os.MkdirAll(filepath.Join(physical, "child"), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(base, "real"), filepath.Join(base, "link")); err != nil {
				t.Fatal(err)
			}
			root := filepath.Join(base, "link", "mod")
			parent := root + string(filepath.Separator) + "child" + string(filepath.Separator) + ".."
			first, second := root, parent
			if tt.parentFirst {
				first, second = parent, root
			}
			before := moduleParseCount
			m1 := ModuleAt(first)
			m2 := ModuleAt(second)
			if m1 != m2 {
				t.Errorf("ModuleAt(%q) and ModuleAt(%q) returned different Modules", first, second)
			}
			if m1.Root != root || m2.Root != root {
				t.Errorf("Roots = %q, %q, want logical root %q", m1.Root, m2.Root, root)
			}
			if m1.Err == nil {
				t.Error("Err = nil, want the invalid logos.toml error")
			}
			if got := moduleParseCount - before; got != 1 {
				t.Errorf("parsed %d times, want once", got)
			}
			if !m1.ClaimError() {
				t.Error("first ClaimError = false, want true")
			}
			if m2.ClaimError() {
				t.Error("ClaimError through the other spelling = true, want false")
			}
			if again := ModuleAt(parent); again.ClaimError() {
				t.Error("ClaimError through a reloaded /.. spelling = true, want false")
			}
		})
	}
}

func TestModuleRootInvalidPrefixes(t *testing.T) {
	for _, tt := range []struct {
		name    string
		wantErr bool
	}{
		{name: "file", wantErr: true},
		{name: "missing"},
		{name: "dangling"},
		{name: "loop", wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			lex := filepath.Join(base, "lex")
			writeModuleFile(t, filepath.Join(lex, "logos.toml"), "[build]\ncgo = \"allow\"\nopt_level = \"O3\"\n")
			writeModuleFile(t, filepath.Join(lex, "a.lgo"), "package p\n")
			bad := filepath.Join(base, "bad")
			switch tt.name {
			case "file":
				writeModuleFile(t, bad, "not a directory\n")
			case "dangling":
				testenv.MustHaveSymlink(t)
				if err := os.Symlink(filepath.Join(base, "nope"), bad); err != nil {
					t.Fatal(err)
				}
			case "loop":
				testenv.MustHaveSymlink(t)
				if err := os.Symlink(bad, bad); err != nil {
					t.Fatal(err)
				}
			}
			spelling := base + string(filepath.Separator) + "bad" + string(filepath.Separator) + ".." + string(filepath.Separator) + "lex"
			if got := filepath.Clean(spelling); got != lex {
				t.Fatalf("fixture: Clean(%q) = %q, want %q", spelling, got, lex)
			}
			m := ModuleAt(spelling)
			if m.Logos() {
				t.Errorf("Logos() = true, want false: census read the lexical directory %q", lex)
			}
			if tt.wantErr {
				if m.Err == nil {
					t.Errorf("Err = nil, want a resolution error for %q", spelling)
				}
				if m.File != nil {
					t.Errorf("File = %+v, want nil, not the lexical directory's config", m.File.Build)
				}
				return
			}
			if m.Err != nil {
				t.Errorf("Err = %v, want nil: a missing prefix yields defaults", m.Err)
			}
			if m.File == nil || m.File.Build.OptLevel != "O2" || m.File.Build.CgoSet {
				t.Errorf("File = %v, want defaults (opt_level O2, cgo unset), not the lexical directory's", m.File)
			}
		})
	}
}

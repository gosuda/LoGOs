// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"path/filepath"
	"testing"

	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/modinfo"
)

func TestTrimpathInvariantLogos(t *testing.T) {
	const importPath = "cmp"
	canonicalDir := filepath.Join(cfg.GOROOTsrc, importPath)
	wantCanonical := cfg.BuildToolchainName == "gc"

	tests := []struct {
		name   string
		mutate func(p *load.Package)
		want   bool
	}{
		{
			name: "canonical standard package",
			want: wantCanonical,
		},
		{
			name: "Dir outside GOROOTsrc",
			mutate: func(p *load.Package) {
				p.Dir = filepath.Join(t.TempDir(), "src", importPath)
			},
			want: false,
		},
		{
			name: "Module set",
			mutate: func(p *load.Package) {
				p.Module = &modinfo.ModulePublic{Path: "example.org/m", Version: "v1.0.0"}
			},
			want: false,
		},
		{
			name: "ForTest set",
			mutate: func(p *load.Package) {
				p.ForTest = importPath
			},
			want: false,
		},
		{
			name: "not standard",
			mutate: func(p *load.Package) {
				p.Standard = false
			},
			want: false,
		},
		{
			name: "ForMain set",
			mutate: func(p *load.Package) {
				p.Internal.ForMain = "main"
			},
			want: false,
		},
		{
			name: "OrigImportPath differs",
			mutate: func(p *load.Package) {
				p.Internal.OrigImportPath = importPath + "_test"
				p.Dir = filepath.Join(cfg.GOROOTsrc, p.Internal.OrigImportPath)
			},
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := new(load.Package)
			p.Dir = canonicalDir
			p.ImportPath = importPath
			p.Standard = true
			p.Internal.OrigImportPath = importPath
			if tc.mutate != nil {
				tc.mutate(p)
			}
			if got := trimpathInvariant(p); got != tc.want {
				t.Errorf("trimpathInvariant(Dir=%q, ImportPath=%q, OrigImportPath=%q, Standard=%v, Module set=%v, ForTest=%q, ForMain=%q) = %v, want %v (toolchain %q)",
					p.Dir, p.ImportPath, p.Internal.OrigImportPath, p.Standard,
					p.Module != nil, p.ForTest, p.Internal.ForMain,
					got, tc.want, cfg.BuildToolchainName)
			}
		})
	}
}

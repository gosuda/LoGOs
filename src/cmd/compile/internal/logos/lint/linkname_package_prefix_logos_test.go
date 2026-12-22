// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"slices"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func TestLinknamePackagePrefix(t *testing.T) {
	const dep = `package bar
func Fn(int) {}
func Match(int) {}
func Later(int) {}
`
	file, err := syntax.Parse(syntax.NewFileBase("bar.go"), strings.NewReader(dep), nil, nil, syntax.CheckBranches)
	if err != nil {
		t.Fatal(err)
	}
	var conf types2.Config
	for _, tc := range []struct {
		path, prefix string
	}{
		{"github.com/foo/bar", "github.com/foo/bar"},
		{"github.com/foo/bar.v2", "github.com/foo/bar%2ev2"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			pkg, err := conf.Check(tc.path, []*syntax.File{file}, nil)
			if err != nil {
				t.Fatal(err)
			}
			const src = `package p
import _ "unsafe"

//go:linkname raw github.com/foo/bar.v2.Fn
func raw(string)

//go:linkname bad PREFIX.Fn
func bad(string)

//go:linkname good PREFIX.Match
func good(int)

//go:linkname unknown PREFIX.Missing
func unknown(string)

//go:linkname later PREFIX.Later
func later(bool)
`
			in := check(t, KindGo, "p.go", strings.ReplaceAll(src, "PREFIX", tc.prefix))
			in.Pkg.SetImports(append(in.Pkg.Imports(), pkg))
			in.Importer = nil
			var got []string
			for _, r := range Run(in) {
				if r.Rule == "correctness::linkname_mismatch" {
					got = append(got, r.Message)
				}
			}
			want := []string{
				"linkname " + tc.prefix + ".Fn has signature func(int); bad declares func(string)",
				"linkname " + tc.prefix + ".Later has signature func(int); later declares func(bool)",
			}
			if !slices.Equal(got, want) {
				t.Errorf("linkname diagnostics = %q, want %q", got, want)
			}
		})
	}
}

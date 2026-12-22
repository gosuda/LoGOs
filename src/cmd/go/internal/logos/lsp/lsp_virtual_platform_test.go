// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"go/build"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestVirtualFileBuildConstraints(t *testing.T) {
	matchFilenameOnly := func(t *testing.T, goos, goarch, dir, name string) bool {
		t.Helper()
		ctxt := &build.Context{
			GOOS:     goos,
			GOARCH:   goarch,
			Compiler: "gc",
			OpenFile: func(string) (io.ReadCloser, error) {
				return io.NopCloser(strings.NewReader("package p\n")), nil
			},
		}
		matched, err := ctxt.MatchFile(dir, name)
		if err != nil {
			t.Fatalf("MatchFile(%q, %q) under GOOS=%s GOARCH=%s: %v", dir, name, goos, goarch, err)
		}
		return matched
	}

	const dir = "pkg"
	sources := []struct {
		name        string
		constrained bool
	}{
		{"plain.lgo", false},
		{"alpha_linux.lgo", true},
		{"alpha_windows.lgo", true},
		{"beta_linux.lgo", true},
		{"archonly_arm64.lgo", true},
		{"both_windows_arm64.lgo", true},
		{"plain_test.lgo", false},
		{"windowsonly_windows_test.lgo", true},
	}
	targets := []struct{ goos, goarch string }{
		{"linux", "amd64"},
		{"windows", "amd64"},
		{"linux", "arm64"},
		{"windows", "arm64"},
	}

	seenVirtual := make(map[string]string, len(sources))
	for _, src := range sources {
		srcPath := filepath.Join(dir, src.name)
		virtual := virtualPath(srcPath)
		if prev, dup := seenVirtual[virtual]; dup {
			t.Errorf("virtualPath(%q) = %q collides with virtualPath(%q)", srcPath, virtual, prev)
		}
		seenVirtual[virtual] = srcPath

		goName := strings.TrimSuffix(src.name, ".lgo") + ".go"
		t.Run(src.name, func(t *testing.T) {
			var sawMatch, sawExclude bool
			for _, target := range targets {
				want := matchFilenameOnly(t, target.goos, target.goarch, dir, goName)
				got := matchFilenameOnly(t, target.goos, target.goarch, dir, filepath.Base(virtual))
				if got != want {
					t.Errorf("under GOOS=%s GOARCH=%s: MatchFile(virtualPath(%q) = %q) = %v, want %v (selection for %q)",
						target.goos, target.goarch, srcPath, filepath.Base(virtual), got, want, goName)
				}
				sawMatch = sawMatch || want
				sawExclude = sawExclude || !want
			}
			if !sawMatch {
				t.Errorf("oracle %q matched under no target; the case cannot distinguish matching from exclusion", goName)
			}
			if src.constrained && !sawExclude {
				t.Errorf("oracle %q matched under every target; the case cannot distinguish matching from exclusion", goName)
			}
			if !src.constrained && sawExclude {
				t.Errorf("oracle %q was excluded under some target; it is not an unrestricted name", goName)
			}
		})
	}
}

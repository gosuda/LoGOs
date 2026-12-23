// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package eject

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPhysicalPathWindowsDriveForms(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "work", "m")
	for _, dir := range []string{
		src,
		filepath.Join(root, "elsewhere", "deep"),
		filepath.Join(root, "elsewhere", "out"),
		filepath.Join(src, "out"),
	} {
		if err := os.MkdirAll(dir, 0777); err != nil {
			t.Fatal(err)
		}
	}
	if len(src) < 2 || src[1] != ':' {
		t.Skipf("temporary directory %q is not on a drive", src)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(src); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(wd); err != nil {
			t.Error(err)
		}
	})
	evaluated := func(path string) string {
		t.Helper()
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			t.Fatal(err)
		}
		return resolved
	}
	check := func(path, want string) {
		t.Helper()
		got, err := physicalPath(path)
		if err != nil {
			t.Fatalf("physicalPath(%q): %v", path, err)
		}
		if got != want {
			t.Errorf("physicalPath(%q) = %q, want %q", path, got, want)
		}
	}

	check(`\logosejectphysicalpathrootout`, filepath.Join(evaluated(src[:2]+`\`), "logosejectphysicalpathrootout"))
	check(src[:2]+"logosejectphysicalpathdriveout", filepath.Join(evaluated(src), "logosejectphysicalpathdriveout"))

	link := filepath.Join(src, "link")
	if err := os.Symlink(filepath.Join(root, "elsewhere", "deep"), link); err != nil {
		t.Skipf("symlink: %v", err)
	}
	check(src+`\link\..\out`, evaluated(filepath.Join(src, "out")))
}

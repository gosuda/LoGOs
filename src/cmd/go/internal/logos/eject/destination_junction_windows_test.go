// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build windows

package eject

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func makeJunction(t *testing.T) (link, target string) {
	t.Helper()
	target = t.TempDir()
	link = filepath.Join(t.TempDir(), "junction")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("mklink /J: %v\n%s", err, out)
	}
	return link, target
}

func TestEjectOutWindowsJunction(t *testing.T) {
	link, target := makeJunction(t)
	st := checkEjectOut(link)
	if st == nil || !st.IsDir() {
		t.Fatalf("checkEjectOut(junction) = %v, want directory", st)
	}
	tst, err := os.Stat(target)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(st, tst) {
		t.Errorf("checkEjectOut(junction) is not the target directory")
	}
	evalTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := resolveEjectPath(link); got != evalTarget {
		t.Errorf("resolveEjectPath(junction) = %q, want %q", got, evalTarget)
	}
}

func TestEjectPublishWindowsJunction(t *testing.T) {
	link, target := makeJunction(t)
	st := checkEjectOut(link)
	parentDir, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil {
		t.Fatal(err)
	}
	private, err := os.MkdirTemp(parentDir, ".logoseject-test")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(private)
	tree := filepath.Join(private, "tree")
	if err := os.Mkdir(tree, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tree, "main.go"), []byte("package x\n"), 0666); err != nil {
		t.Fatal(err)
	}
	beginPublication(link, link, st, private).publish()
	if _, err := os.Stat(filepath.Join(target, "main.go")); err != nil {
		t.Fatalf("published through junction: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(link, "main.go")); err != nil || string(data) != "package x\n" {
		t.Errorf("link main.go = %q, %v; want published file", data, err)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeIrregular == 0 {
		t.Errorf("junction was replaced: mode = %v, err = %v", fi.Mode(), err)
	}
}

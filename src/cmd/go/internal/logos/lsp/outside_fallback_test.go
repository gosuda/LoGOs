// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"internal/testenv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFallbackFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceSiblingModuleFreeLogos(t *testing.T) {
	_, tc := realWorkspace(t)
	t.Setenv("GO111MODULE", "on")
	t.Setenv("GOWORK", "")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeFallbackFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse ./app\n")
	writeFallbackFile(t, filepath.Join(root, "app", "go.mod"), "module example.com/app\n\ngo 1.27\n")
	writeFallbackFile(t, filepath.Join(root, "app", "a.go"), "package app\n")
	dir := filepath.Join(root, "scratch")
	path := filepath.Join(dir, "a.lgo")
	writeFallbackFile(t, path, aLgo)

	low, err := tc.Lower(t.Context(), dir, map[string][]byte{path: []byte(aLgo)})
	if err != nil {
		t.Fatalf("Lower in a module-free sibling of a workspace module = %v, want a lowering", err)
	}
	if len(low.Files) != 1 || len(low.Missing) != 0 {
		t.Fatalf("Lower in a module-free sibling of a workspace module = %+v, want the one file lowered", low)
	}
}

func TestGopathAutoLogosImport(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GO111MODULE", "auto")
	t.Setenv("GOWORK", "off")
	gopath, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOPATH", gopath)
	appDir := filepath.Join(gopath, "src", "example.com", "app")
	writeFallbackFile(t, filepath.Join(appDir, "app.lgo"), "package app\n\nimport \"example.com/dep\"\n\nfunc Value() int {\n\treturn dep.Base()\n}\n")
	writeFallbackFile(t, filepath.Join(gopath, "src", "example.com", "dep", "dep.go"), "package dep\n\nfunc Base() int { return 1 }\n")
	tc := newToolchain(testenv.GoToolPath(t))
	ctx := t.Context()

	low, err := tc.Lower(ctx, appDir, nil)
	if err != nil {
		t.Fatalf("Lower in a GOPATH package under GO111MODULE=auto = %v, want a lowering", err)
	}
	if len(low.Files) != 1 || len(low.Missing) != 0 {
		t.Fatalf("Lower in a GOPATH package under GO111MODULE=auto = %+v, want the one file lowered", low)
	}
	diags, err := tc.Diagnose(ctx, appDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diags {
		if strings.Contains(d.Message, "example.com/dep") {
			t.Errorf("diagnostic = %q, want the GOPATH-only import resolved", d.Message)
		}
	}
}

func TestTempRootLogosFile(t *testing.T) {
	_, tc := realWorkspace(t)
	t.Setenv("GO111MODULE", "on")
	t.Setenv("GOWORK", "off")
	dir := os.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	path := filepath.Join(dir, "logoslsp-temp-root.lgo")
	if err := os.WriteFile(path, []byte(aLgo), 0o666); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)

	low, err := tc.Lower(t.Context(), dir, map[string][]byte{path: []byte(aLgo)})
	if err != nil {
		t.Fatalf("Lower directly in the system temp root = %v, want a lowering", err)
	}
	if len(low.Files) != 1 || len(low.Missing) != 0 {
		t.Fatalf("Lower directly in the system temp root = %+v, want the one file lowered", low)
	}
}

func TestSymlinkedStandaloneDirUnsavedLogos(t *testing.T) {
	_, tc := realWorkspace(t)
	t.Setenv("GO111MODULE", "on")
	t.Setenv("GOWORK", "off")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "scratch")
	if err := os.MkdirAll(target, 0o777); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(link, "hello.lgo")
	unsaved := "// unsaved\n" + aLgo

	low, err := tc.Lower(t.Context(), link, map[string][]byte{path: []byte(unsaved)})
	if err != nil {
		t.Fatalf("Lower of an unsaved file in a symlinked module-free directory = %v, want a lowering", err)
	}
	if len(low.Files) != 1 || len(low.Missing) != 0 {
		t.Fatalf("Lower of an unsaved file in a symlinked module-free directory = %+v, want the one file lowered", low)
	}
}

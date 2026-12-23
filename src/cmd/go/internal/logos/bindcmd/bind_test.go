// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"cmd/go/internal/gover"

	"golang.org/x/mod/modfile"
)

func TestSourceSelectionFromGOFLAGS(t *testing.T) {
	got := sourceSelectionFromGOFLAGS([]string{"-mod=mod", "-tags=one,two", "-x", "--tags=three"})
	if got != "-tags=one,two --tags=three" {
		t.Fatalf("sourceSelectionFromGOFLAGS = %q", got)
	}
	if got := sourceSelectionFromGOFLAGS([]string{"-mod=mod", "-x"}); got != "" {
		t.Fatalf("without source selection = %q", got)
	}
}

func TestWithoutEnv(t *testing.T) {
	got := withoutEnv([]string{"CC=host", "CXX=host++", "GOOS=linux"}, "CC", "CXX")
	if !slices.Equal(got, []string{"GOOS=linux"}) {
		t.Fatalf("withoutEnv = %v", got)
	}
}

func TestWorkFileDataPreservesWorkspaceReplacement(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	t.Chdir(t.TempDir())
	for _, dir := range []string{"app", "local/dep"} {
		if err := os.MkdirAll(dir, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	write("go.work", "go 1.26\n\nuse ./app\n\nreplace example.com/dep => ./local/dep\n")
	bridge := filepath.Join(t.TempDir(), "bridge")
	data, err := workFileData(bridge, nil)
	if err != nil {
		t.Fatal(err)
	}
	wf, err := modfile.ParseWork("generated.work", data, nil)
	if err != nil {
		t.Fatalf("generated workspace does not parse: %v\n%s", err, data)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	wantUse := []string{filepath.Clean(bridge), filepath.Join(cwd, "app")}
	var gotUse []string
	for _, use := range wf.Use {
		gotUse = append(gotUse, use.Path)
	}
	slices.Sort(gotUse)
	slices.Sort(wantUse)
	if !slices.Equal(gotUse, wantUse) {
		t.Fatalf("uses = %v, want %v\n%s", gotUse, wantUse, data)
	}
	if len(wf.Replace) != 1 || wf.Replace[0].New.Path != filepath.Join(cwd, "local/dep") {
		t.Fatalf("replace = %#v\n%s", wf.Replace, data)
	}
	if wf.Go == nil || wf.Go.Version != gover.Local() {
		t.Fatalf("go version = %#v, want the running toolchain version\n%s", wf.Go, data)
	}
}

func TestRemoveStaleLibraries(t *testing.T) {
	output := t.TempDir()
	library := "liblogosp.so"
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte{1}, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(output, "jniLibs", "arm64-v8a", library))
	write(filepath.Join(output, "jniLibs", "x86_64", library))
	write(filepath.Join(output, "jniLibs", "x86_64", "other.so"))
	b := &binding{library: "logosp"}
	b.removeStaleLibraries(output, map[string]string{"arm64-v8a": "new"})
	if _, err := os.Stat(filepath.Join(output, "jniLibs", "arm64-v8a", library)); err != nil {
		t.Fatalf("current library removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(output, "jniLibs", "x86_64", library)); !os.IsNotExist(err) {
		t.Fatalf("stale library remains: %v", err)
	}
	if _, err := os.Stat(filepath.Join(output, "jniLibs", "x86_64", "other.so")); err != nil {
		t.Fatalf("unrelated library removed: %v", err)
	}
}

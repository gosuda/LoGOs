// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"internal/testenv"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const listOutcomeEnv = "LOGOS_LSP_TEST_LIST_OUTCOME"

func runListOutcome(mode string) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	dir, err := os.Getwd()
	if err != nil {
		return fail(err)
	}
	out := json.NewEncoder(os.Stdout)
	if err := out.Encode(map[string]string{"Dir": filepath.Join(dir, "dep")}); err != nil {
		return fail(err)
	}
	if _, err := os.Stat("attempted"); err == nil {
		mode = "retry"
	} else if !errors.Is(err, os.ErrNotExist) {
		return fail(err)
	} else if err := os.WriteFile("attempted", nil, 0o600); err != nil {
		return fail(err)
	}
	if strings.HasPrefix(mode, "cleanup-") {
		if err := os.Rename("scratch", "saved"); err != nil {
			return fail(err)
		}
		if err := os.Symlink("scratch", "scratch"); err != nil {
			return fail(err)
		}
	}
	switch mode {
	case "failed", "cleanup-failed":
		fmt.Fprintln(os.Stderr, "driver failed:", strings.Repeat("x", 16384))
		return 1
	case "dependency-only":
		return 0
	case "broken-source":
		if !slices.Contains(os.Args, "-e") {
			return fail(errors.New("missing -e"))
		}
		if err := out.Encode(map[string]any{
			"Dir": dir, "GoFiles": []string{"a.lgo"},
			"Incomplete": true, "Error": map[string]string{"Err": "declared and not used: x"},
		}); err != nil {
			return fail(err)
		}
		if err := json.NewEncoder(os.Stderr).Encode(map[string]string{
			"schema_version": "1.0", "file": filepath.Join(dir, "a.lgo"), "message": "declared and not used: x",
		}); err != nil {
			return fail(err)
		}
		return 0
	case "missing-import":
		if err := out.Encode(map[string]any{
			"ImportPath": "example.com/missing",
			"DepOnly":    true,
			"Incomplete": true,
			"Error": map[string]any{
				"ImportStack": []string{"example.com/app"},
				"Pos":         filepath.Join(dir, "a.go") + ":3:8",
				"Err":         "no required module provides package example.com/missing",
			},
		}); err != nil {
			return fail(err)
		}
	case "drive-case":
		volume := filepath.VolumeName(dir)
		rootDir := strings.ToUpper(volume) + dir[len(volume):]
		if err := out.Encode(map[string]any{
			"Dir":        rootDir,
			"GoFiles":    []string{"a.lgo"},
			"LogosDiags": []any{map[string]string{"schema_version": "1.0", "file": filepath.Join(rootDir, "a.lgo"), "message": "unused x"}},
		}); err != nil {
			return fail(err)
		}
		return 0
	case "truncated":
		fmt.Print(`{"Dir":`)
		return 0
	}
	message := "unused x"
	if mode != "retry" {
		message = "stale diagnostic"
	}
	if err := out.Encode(map[string]any{
		"Dir":        dir,
		"GoFiles":    []string{"a.lgo"},
		"LogosHints": []string{"root"},
		"LogosDiags": []any{map[string]string{"schema_version": "1.0", "file": filepath.Join(dir, "a.lgo"), "message": message}},
	}); err != nil {
		return fail(err)
	}
	if mode == "interrupted" {
		p, err := os.FindProcess(os.Getpid())
		if err != nil {
			return fail(err)
		}
		if err := p.Kill(); err != nil {
			return fail(err)
		}
	}
	switch mode {
	case "trailing-delimiter":
		fmt.Print("]")
	case "missing-dir":
		fmt.Print(`{"message":"not a package"}`)
	case "null":
		fmt.Print("null")
	case "root-failed":
		fmt.Fprintln(os.Stderr, "driver failed after root")
		return 1
	}
	return 0
}

func TestListBrokenSourceStderr(t *testing.T) {
	testenv.MustHaveExec(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(listOutcomeEnv, "broken-source")
	dir := t.TempDir()
	path := filepath.Join(dir, "a.lgo")
	buffers := map[string][]byte{path: []byte("package a\nfunc f() { x := 1 }\n")}
	tc := newToolchain(exe)
	diags, err := tc.Diagnose(t.Context(), dir, buffers)
	if err != nil || len(diags) != 1 || diags[0].File != path || diags[0].Message != "declared and not used: x" {
		t.Fatalf("Diagnose = %+v, %v; want stderr diagnostic for %s", diags, err, path)
	}
	low, err := tc.Lower(t.Context(), dir, buffers)
	if err != nil || low == nil || len(low.Files) != 0 || !slices.Equal(low.Missing, []string{path}) {
		t.Errorf("Lower = %+v, %v; want only %s missing", low, err, path)
	}
}

func TestListRealBrokenSourceOutcome(t *testing.T) {
	root, tc := realWorkspace(t)
	dir := filepath.Join(root, "lmod", "a")
	path := filepath.Join(dir, "a.lgo")
	broken := strings.Replace(workspaceA, "return string(data), nil", "x := 1\n\treturn string(data), nil", 1)
	ov, err := newOverlay(map[string][]byte{path: []byte(broken)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ov.release(); err != nil {
			t.Error(err)
		}
	}()
	stdout, stderr, err := tc.run(t.Context(), dir, "list", "-e", "-deps", "-export", "-compiled", "-buildvcs=false", "-json", "--json-diagnostics", "-overlay="+ov.json, ".")
	if err != nil {
		t.Fatalf("real logos list -e on broken source: %v; stderr: %.1024s", err, stderr)
	}
	dec := json.NewDecoder(bytes.NewReader(stdout))
	var pkgs []compiledPkg
	for {
		var pkg compiledPkg
		if err := dec.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		pkgs = append(pkgs, pkg)
	}
	if !slices.ContainsFunc(pkgs, func(p compiledPkg) bool {
		return p.Dir == dir && slices.Contains(p.GoFiles, "a.lgo")
	}) {
		t.Fatalf("real logos list -e did not report %s among %d packages", path, len(pkgs))
	}
	diags := parseCompiledDiags(stderr, ov, pkgs)[dir]
	if !slices.ContainsFunc(diags, func(d Diagnostic) bool {
		return d.File == path && strings.Contains(d.Message, "declared and not used")
	}) {
		t.Fatalf("real logos list -e diagnostics = %+v; want unused x in %s", diags, path)
	}
	t.Logf("real logos list -e: exit 0, root %s, %d packages, %d stderr bytes, diagnostics %+v", dir, len(pkgs), len(stderr), diags)
}

func TestListRejectsIncompleteRun(t *testing.T) {
	testenv.MustHaveExec(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"failed", "dependency-only", "truncated", "interrupted", "trailing-delimiter", "missing-dir", "null", "root-failed"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv(listOutcomeEnv, mode)
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			t.Setenv("TMP", tmp)
			tc := newToolchain(exe)
			path := filepath.Join(dir, "a.lgo")
			buffers := map[string][]byte{path: []byte("package a\nfunc f() { x := 1 }\n")}
			ctx := t.Context()
			if _, err := tc.Lower(ctx, dir, buffers); err == nil {
				t.Error("Lower accepted incomplete list output")
			} else if mode == "failed" && (!strings.Contains(err.Error(), "driver failed") || len(err.Error()) > 4096) {
				t.Errorf("want bounded driver failure, got %d bytes: %.100s", len(err.Error()), err)
			}
			checkClean := func() {
				t.Helper()
				if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
					t.Errorf("overlay directory after list = %v, %v; want empty", files, err)
				}
			}
			checkClean()
			if diags, err := tc.Diagnose(ctx, dir, buffers); err != nil || len(diags) != 1 || diags[0].File != path || diags[0].Message != "unused x" {
				t.Errorf("Diagnose after failure = %+v, %v; want root diagnostic", diags, err)
			}
			if hints, err := tc.Hints(ctx, dir, buffers); err != nil || string(hints) != `["root"]` {
				t.Errorf("Hints after failure = %s, %v; want root hints", hints, err)
			}
			if low, err := tc.Lower(ctx, dir, buffers); err != nil || low == nil || !slices.Equal(low.Missing, []string{path}) {
				t.Errorf("Lower after failure = %+v, %v; want broken root file missing", low, err)
			}
			checkClean()
		})
	}
}

func TestListReturnsOverlayCleanupError(t *testing.T) {
	testenv.MustHaveExec(t)
	testenv.MustHaveSymlink(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"cleanup-success", "cleanup-failed"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			tmp := filepath.Join(dir, "scratch")
			if err := os.Mkdir(tmp, 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", tmp)
			t.Setenv("TMP", tmp)
			t.Setenv(listOutcomeEnv, mode)
			_, err := newToolchain(exe).Lower(t.Context(), dir, nil)
			if _, linkErr := os.Readlink(tmp); linkErr != nil {
				t.Fatal(linkErr)
			}
			if err == nil || !strings.Contains(err.Error(), tmp) {
				t.Errorf("Lower = %v; want overlay removal error under %s", err, tmp)
			}
			if mode == "cleanup-failed" && (err == nil || !strings.Contains(err.Error(), "driver failed")) {
				t.Errorf("Lower lost primary failure: %v", err)
			}
		})
	}
}

func TestListAcceptsMissingImportDependency(t *testing.T) {
	testenv.MustHaveExec(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv(listOutcomeEnv, "missing-import")
	path := filepath.Join(dir, "a.lgo")
	buffers := map[string][]byte{path: []byte("package a\nfunc f() { x := 1 }\n")}
	low, err := newToolchain(exe).Lower(t.Context(), dir, buffers)
	if err != nil {
		t.Fatalf("Lower with missing-import dependency: %v", err)
	}
	if len(low.Files) != 0 {
		t.Errorf("Lower.Files = %v; want no files", low.Files)
	}
	if !slices.Equal(low.Missing, []string{path}) {
		t.Errorf("Lower.Missing = %v; want [%s]", low.Missing, path)
	}
	depDir := filepath.Join(dir, "dep")
	if !slices.Equal(low.Dirs, []string{depDir, dir}) {
		t.Errorf("Lower.Dirs = %v; want [%s %s]", low.Dirs, depDir, dir)
	}
}

func TestListAcceptsWindowsDriveCaseRoot(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows drive-letter volume names")
	}
	testenv.MustHaveExec(t)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	volume := filepath.VolumeName(dir)
	requested := strings.ToLower(volume) + dir[len(volume):]
	t.Setenv(listOutcomeEnv, "drive-case")
	path := filepath.Join(requested, "a.lgo")
	buffers := map[string][]byte{path: []byte("package a\nfunc f() { x := 1 }\n")}
	canonicalRoot := strings.ToUpper(volume) + requested[len(volume):]
	canonicalPath := filepath.Join(canonicalRoot, "a.lgo")
	ctx := t.Context()
	tc := newToolchain(exe)
	low, err := tc.Lower(ctx, requested, buffers)
	if err != nil {
		t.Fatalf("Lower with requested dir %s and drive-case root: %v", requested, err)
	}
	if len(low.Files) != 0 || !slices.Equal(low.Missing, []string{canonicalPath}) {
		t.Errorf("Lower = %+v; want [%s] missing and no files", low, canonicalPath)
	}
	diags, err := tc.Diagnose(ctx, requested, buffers)
	if err != nil || len(diags) != 1 || diags[0].File != canonicalPath || diags[0].Message != "unused x" {
		t.Errorf("Diagnose = %+v, %v; want one diagnostic for %s with message %q", diags, err, canonicalPath, "unused x")
	}
}

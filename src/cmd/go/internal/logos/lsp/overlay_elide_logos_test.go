// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func countLoweredCacheFiles(t *testing.T, cacheDir string) int {
	t.Helper()
	lowered := 0
	err := filepath.WalkDir(cacheDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if strings.Contains(path, string(filepath.Separator)+"logos-lowered"+string(filepath.Separator)) && d.Name() != ".lock" {
			lowered++
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return lowered
}

func TestNewOverlayElidesDiskIdenticalBuffers(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	savedPath := filepath.Join(dir, "saved.lgo")
	dirtyPath := filepath.Join(dir, "dirty.lgo")
	missingPath := filepath.Join(dir, "virtual.lgo")
	savedContent := []byte("package p\n\nfunc Saved() int { return 1 }\n")
	if err := os.WriteFile(savedPath, savedContent, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dirtyPath, []byte("package p\n\nfunc Dirty() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ov, err := newOverlay(elideDiskIdenticalBuffers(map[string][]byte{
		savedPath:   savedContent,
		dirtyPath:   []byte("package p\n\nfunc Dirty() int { return 2 }\n"),
		missingPath: []byte("package p\n\nfunc Virtual() int { return 3 }\n"),
	}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if releaseErr := ov.release(); releaseErr != nil {
			t.Errorf("release overlay: %v", releaseErr)
		}
	}()

	raw, err := os.ReadFile(ov.json)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Replace map[string]string `json:"Replace"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{canonicalPath(savedPath), lowerDrivePath(canonicalPath(savedPath))} {
		if _, found := parsed.Replace[key]; found {
			t.Errorf("disk-identical saved buffer %s (key %s) should be elided from overlay Replace: %v", savedPath, key, parsed.Replace)
		}
	}
	if elidedLower := elideDiskIdenticalBuffers(map[string][]byte{lowerDrivePath(savedPath): savedContent}); len(elidedLower) != 0 {
		t.Errorf("lowercase drive-letter path %s should elide cleanly when matching disk: %v", lowerDrivePath(savedPath), elidedLower)
	}
	if _, found := parsed.Replace[canonicalPath(dirtyPath)]; !found {
		t.Errorf("modified buffer %s missing from overlay Replace: %v", dirtyPath, parsed.Replace)
	}
	if _, found := parsed.Replace[canonicalPath(missingPath)]; !found {
		t.Errorf("non-existent buffer %s missing from overlay Replace: %v", missingPath, parsed.Replace)
	}
}

func TestToolchainSavedBufferElisionAndZeroLoweredCachePollution(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "gocache")
	t.Setenv("GOCACHE", cacheDir)
	root, tc := realWorkspace(t)
	ctx := t.Context()
	aDir := filepath.Join(root, "lmod", "a")
	aPath := filepath.Join(aDir, "a.lgo")

	low1, err := tc.Lower(ctx, aDir, map[string][]byte{aPath: []byte(workspaceA)})
	if err != nil {
		t.Fatalf("Lower(saved buffer): %v", err)
	}
	if len(low1.Files) != 1 || low1.Files[0].Path != aPath {
		t.Fatalf("Lower(saved buffer) = %+v, want %s", low1, aPath)
	}
	if got := countLoweredCacheFiles(t, cacheDir); got != 0 {
		t.Fatalf("logos lsp unexpectedly wrote %d files into logos-lowered/", got)
	}

	for i := range 3 {
		unsaved := "// unsaved keystroke " + strconv.Itoa(i) + "\n" + workspaceA
		lowEdit, editErr := tc.Lower(ctx, aDir, map[string][]byte{aPath: []byte(unsaved)})
		if editErr != nil {
			t.Fatalf("Lower(unsaved %d): %v", i, editErr)
		}
		if len(lowEdit.Files) != 1 || !strings.Contains(string(lowEdit.Files[0].Out), "// unsaved keystroke "+strconv.Itoa(i)) {
			t.Fatalf("Lower(unsaved %d) missing edit: %+v", i, lowEdit)
		}
	}
	if got := countLoweredCacheFiles(t, cacheDir); got != 0 {
		t.Fatalf("unsaved keystrokes polluted logos-lowered/: count=%d", got)
	}

	freshTC := newToolchain(tc.exe)
	hintsRaw, err := freshTC.Hints(ctx, aDir, map[string][]byte{aPath: []byte(workspaceA)})
	if err != nil || len(hintsRaw) == 0 {
		t.Fatalf("Hints(saved buffer via fresh toolchain) = (%s, %v), want non-empty hints", hintsRaw, err)
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package list

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cmd/go/internal/load"
)

func TestLogosLoweredCompiledAndOverlay(t *testing.T) {
	stage := t.TempDir()
	cacheRoot := t.TempDir()
	pkgDir := t.TempDir()

	srcLgo := filepath.Join(pkgDir, "api.lgo")
	if err := os.WriteFile(srcLgo, []byte("package mobile\nfunc Double(n int) (int, error) { return n * 2, nil }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stagePkgDir := filepath.Join(stage, "example.com", "mobile")
	if err := os.MkdirAll(stagePkgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	loweredBody := "package mobile\n\nfunc Double(n int) (int, error) { return n * 2, nil }\n"
	if err := os.WriteFile(filepath.Join(stagePkgDir, "api.go"), []byte(loweredBody), 0o600); err != nil {
		t.Fatal(err)
	}

	p := &load.Package{
		PackagePublic: load.PackagePublic{
			Dir:             pkgDir,
			ImportPath:      "example.com/mobile",
			Name:            "mobile",
			GoFiles:         []string{"api.lgo"},
			CompiledGoFiles: []string{srcLgo},
		},
	}

	cachedPath, err := logosPersistLoweredFile(cacheRoot, p.ImportPath, "api.lgo", []byte(loweredBody))
	if err != nil {
		t.Fatalf("logosPersistLoweredFile: %v", err)
	}
	if !strings.HasSuffix(cachedPath, ".go") {
		t.Fatalf("cached lowered path %q lacks .go extension", cachedPath)
	}
	gotBytes, err := os.ReadFile(cachedPath)
	if err != nil || string(gotBytes) != loweredBody {
		t.Fatalf("cached lowered content = %q (err=%v), want %q", string(gotBytes), err, loweredBody)
	}

	// Same-length poisoned file must be rejected by content verification and overwritten.
	poisoned := strings.Repeat("x", len(loweredBody))
	if err := os.WriteFile(cachedPath, []byte(poisoned), 0o600); err != nil {
		t.Fatal(err)
	}
	reverifiedPath, err := logosPersistLoweredFile(cacheRoot, p.ImportPath, "api.lgo", []byte(loweredBody))
	if err != nil || reverifiedPath != cachedPath {
		t.Fatalf("reverify logosPersistLoweredFile = (%q, %v)", reverifiedPath, err)
	}
	gotBytes, err = os.ReadFile(cachedPath)
	if err != nil || string(gotBytes) != loweredBody {
		t.Fatalf("poisoned file survived content check: %q", string(gotBytes))
	}

	logosRewriteCompiledToLowered([]*load.Package{p}, stage, cacheRoot)
	if len(p.CompiledGoFiles) != 1 || p.CompiledGoFiles[0] != cachedPath {
		t.Fatalf("CompiledGoFiles = %v, want [%s]", p.CompiledGoFiles, cachedPath)
	}

	overlayPath := filepath.Join(t.TempDir(), "lowered-overlay.json")
	p.CompiledGoFiles = []string{srcLgo}
	if err := logosWriteLoweredOverlay([]*load.Package{p}, stage, overlayPath); err != nil {
		t.Fatalf("logosWriteLoweredOverlay: %v", err)
	}
	raw, err := os.ReadFile(overlayPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Replace map[string]string `json:"Replace"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("unmarshal overlay: %v", err)
	}
	mapped, ok := parsed.Replace[srcLgo]
	if !ok || !strings.HasSuffix(mapped, "api.go") {
		t.Fatalf("overlay Replace[%q] = %q (ok=%v), want *.go", srcLgo, mapped, ok)
	}
	if data, err := os.ReadFile(mapped); err != nil || string(data) != loweredBody {
		t.Fatalf("overlay target read = %q (err=%v), want %q", string(data), err, loweredBody)
	}
}

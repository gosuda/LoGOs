// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package list

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"internal/logosfile"
	"os"
	"path/filepath"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
)

var (
	logosLoweredCompiled   bool
	logosLoweredOverlayOut string
)

func logosRegisterCompiledMobileFlags() {
	if !cfg.Logos {
		return
	}
	CmdList.Flag.BoolVar(&logosLoweredCompiled, "logos-lowered-compiled", false, "")
	CmdList.Flag.StringVar(&logosLoweredOverlayOut, "logos-overlay", "", "")
}

func logosWantLoweredCompiled() bool {
	if !cfg.Logos || !*listCompiled {
		return false
	}
	return logosLoweredCompiled || logosLoweredOverlayOut != "" || os.Getenv("LOGOS_COMPILED_LOWERED") == "1"
}

func logosApplyCompiledMobile(pkgs []*load.Package, stage string) {
	if stage == "" || !cfg.Logos || !*listCompiled {
		return
	}
	if logosLoweredOverlayOut != "" {
		if err := logosWriteLoweredOverlay(pkgs, stage, logosLoweredOverlayOut); err != nil {
			base.Fatalf("go: %v", err)
		}
	}
	if logosLoweredCompiled || os.Getenv("LOGOS_COMPILED_LOWERED") == "1" {
		cacheRoot, err := logosLoweredCacheRoot()
		if err != nil {
			base.Fatalf("go: %v", err)
		}
		logosRewriteCompiledToLowered(pkgs, stage, cacheRoot)
	}
}

func logosLoweredCacheRoot() (string, error) {
	dir, _, err := cache.DefaultDir()
	if err != nil {
		return "", fmt.Errorf("locate lowered build cache: %w", err)
	}
	if dir == "" || dir == "off" {
		return "", errors.New("GOCACHE=off disables -logos-lowered-compiled; use -logos-overlay=FILE instead")
	}
	return filepath.Join(dir, "logos-lowered"), nil
}

func logosPersistLoweredFile(cacheRoot, importPath, origName string, data []byte) (string, error) {
	sum := sha256.Sum256(append([]byte(importPath+"\x00"+origName+"\x00"), data...))
	bucket := hex.EncodeToString(sum[:12])
	dir := filepath.Join(cacheRoot, bucket)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create lowered cache directory: %w", err)
	}
	dst := filepath.Join(dir, logosEjectedName(filepath.Base(origName)))
	if fi, err := os.Lstat(dst); err == nil {
		if fi.Mode().IsRegular() && fi.Size() == int64(len(data)) {
			if existing, readErr := os.ReadFile(dst); readErr == nil && bytes.Equal(existing, data) {
				return dst, nil
			}
		}
		_ = os.Remove(dst)
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*.go")
	if err != nil {
		return "", fmt.Errorf("stage lowered file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("write lowered file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return "", fmt.Errorf("close lowered file: %w", err)
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		if existing, readErr := os.ReadFile(dst); readErr == nil && bytes.Equal(existing, data) {
			return dst, nil
		}
		return "", fmt.Errorf("commit lowered file: %w", err)
	}
	return dst, nil
}

func logosRewriteCompiledToLowered(pkgs []*load.Package, stage, cacheRoot string) {
	for _, p := range pkgs {
		if p.Standard || len(p.CompiledGoFiles) == 0 {
			continue
		}
		stageDir := filepath.Join(stage, filepath.FromSlash(p.ImportPath))
		for i, cf := range p.CompiledGoFiles {
			baseName := filepath.Base(cf)
			if !logosfile.Is(baseName) {
				continue
			}
			loweredPath := filepath.Join(stageDir, logosEjectedName(baseName))
			data, err := os.ReadFile(loweredPath)
			if err != nil {
				continue
			}
			persisted, err := logosPersistLoweredFile(cacheRoot, p.ImportPath, baseName, data)
			if err != nil {
				continue
			}
			p.CompiledGoFiles[i] = persisted
		}
	}
}

func logosWriteLoweredOverlay(pkgs []*load.Package, stage, overlayOut string) error {
	absOverlay, err := filepath.Abs(overlayOut)
	if err != nil {
		return fmt.Errorf("resolve overlay output: %w", err)
	}
	backingRoot := absOverlay + ".d"
	if err := os.MkdirAll(filepath.Dir(absOverlay), 0o755); err != nil {
		return fmt.Errorf("create overlay parent directory: %w", err)
	}
	replace := make(map[string]string)
	for _, p := range pkgs {
		if p.Standard {
			continue
		}
		stageDir := filepath.Join(stage, filepath.FromSlash(p.ImportPath))
		for _, name := range p.GoFiles {
			if !logosfile.Is(name) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(stageDir, logosEjectedName(name)))
			if err != nil {
				continue
			}
			dst := filepath.Join(backingRoot, filepath.FromSlash(p.ImportPath), logosEjectedName(name))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return fmt.Errorf("create overlay backing directory: %w", err)
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return fmt.Errorf("write overlay backing file: %w", err)
			}
			srcPath := filepath.Join(p.Dir, name)
			if absSrc, err := filepath.Abs(srcPath); err == nil {
				srcPath = absSrc
			}
			replace[srcPath] = dst
		}
	}
	raw, err := json.MarshalIndent(struct {
		Replace map[string]string `json:"Replace"`
	}{Replace: replace}, "", "\t")
	if err != nil {
		return fmt.Errorf("marshal lowered overlay: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(absOverlay, raw, 0o644); err != nil {
		return fmt.Errorf("write lowered overlay: %w", err)
	}
	return nil
}

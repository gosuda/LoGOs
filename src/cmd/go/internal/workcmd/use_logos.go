// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package workcmd

import (
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modload"
	"cmd/go/internal/toolchain"

	"golang.org/x/mod/modfile"
)

// useMemberRoot resolves the go.work use path dir of the workspace in
// workDir. In logos mode it names the physical member the loader reads, so
// a symlink before .. selects the same module the build compiles; plain go
// keeps the upstream lexical join.
func useMemberRoot(workDir, dir string) (string, error) {
	if cfg.Logos {
		return settings.WorkspaceMemberRoot(workDir, dir)
	}
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir), nil
	}
	return filepath.Join(workDir, dir), nil
}

// logosUseArg resolves a go work use argument whose .. elements a symlink
// redirects. It returns the spelling to record, relative to the working
// directory when the argument was relative, and the physical directory to
// walk for -r. Plain go, Windows, and arguments without a redirecting ..
// keep useDir for both.
func logosUseArg(useDir string) (spelling, walkDir string, err error) {
	if !cfg.Logos || filepath.Separator == '\\' || !strings.Contains(useDir, "..") {
		return useDir, useDir, nil
	}
	root, redirected, err := settings.RedirectedRoot(base.Cwd(), useDir)
	if err != nil || !redirected {
		return useDir, useDir, err
	}
	if filepath.IsAbs(useDir) {
		return root, root, nil
	}
	if rel, err := filepath.Rel(base.Cwd(), root); err == nil {
		return rel, root, nil
	}
	return root, root, nil
}

// useWalkDir applies the -r policy to the directory path that the walk of
// walkRoot visits under name. The root itself is walked even when named
// vendor, in plain go and logos alike, while vendor directories below it are
// skipped. A walk redirected by logosUseArg reports the path under useDir,
// the spelling recorded in go.work.
func useWalkDir(path, name, walkRoot, walkDir, useDir string) (dir string, skip bool) {
	if name == "vendor" && path != walkRoot {
		return "", true
	}
	if walkDir != useDir {
		path = filepath.Join(useDir, strings.TrimPrefix(path, walkDir))
	}
	return path, false
}

// logosWalkFailed reports a logos -r walk error and tells the caller to skip
// the stale-entry cleanup, which would otherwise drop live members that the
// aborted walk never reached. Plain go ignores the error as upstream does.
func logosWalkFailed(sw *toolchain.Switcher, err error) bool {
	if err == nil || !cfg.Logos {
		return false
	}
	sw.Error(err)
	return true
}

// logosRecordModulePath fills the module path of a logos go.work use entry
// from the member's go.mod. Plain go leaves use entries unannotated.
func logosRecordModulePath(use *modfile.Use, mf *modfile.File) {
	if cfg.Logos && use.ModulePath == "" && mf.Module != nil {
		use.ModulePath = mf.Module.Mod.Path
	}
}

func logosUseCanonical(workDir, absDir, canonical string) string {
	if !cfg.Logos || filepath.Separator == '\\' || filepath.IsAbs(canonical) {
		return canonical
	}
	resolvedAbsDir, err := logosPartialEval(absDir)
	if err != nil {
		return canonical
	}
	resolved, _ := settings.WorkspaceMemberRoot(workDir, canonical)
	if resolvedCanonical, err := logosPartialEval(resolved); err == nil && resolvedCanonical == resolvedAbsDir {
		return canonical
	}
	resolvedWorkDir, err := logosPartialEval(workDir)
	if err != nil {
		return canonical
	}
	rel, err := filepath.Rel(resolvedWorkDir, resolvedAbsDir)
	if err != nil {
		return canonical
	}
	return modload.ToDirectoryPath(filepath.ToSlash(rel))
}

func logosPartialEval(path string) (string, error) {
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(path)
		if err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Join(parts...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return "", err
		}
		suffix = append([]string{filepath.Base(path)}, suffix...)
		path = parent
	}
}

func logosUseRoot(workDir, absDir, dir string) string {
	if !cfg.Logos {
		return absDir
	}
	root, err := useMemberRoot(workDir, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return absDir
	}
	return root
}

func logosLiveMember(workDir, dir string) bool {
	if !cfg.Logos {
		return false
	}
	root, err := useMemberRoot(workDir, dir)
	if err != nil {
		return false
	}
	fi, err := fsys.Stat(filepath.Join(root, "go.mod"))
	return err == nil && fi.Mode().IsRegular()
}

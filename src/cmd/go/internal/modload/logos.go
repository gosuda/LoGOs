// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package modload

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/search"
	"cmd/internal/pkgpattern"
)

// logosDirHasGoFiles reports whether dir holds a plausible Go-family
// source file: a regular file whose name satisfies cfg.IsGoFile.
// It mirrors fsys.IsGoDir (which stays untouched) for logos mode,
// including the symlink-target check, but admits .lgo and alias
// extensions through the shared cfg predicate.
func logosDirHasGoFiles(dir string) (bool, error) {
	fis, err := fsys.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		// Mirror fsys.IsGoDir: a path that exists but is not a
		// directory holds no Go files.
		if fi, statErr := fsys.Stat(dir); statErr == nil && !fi.IsDir() {
			return false, nil
		}
		return false, err
	}

	var firstErr error
	for _, d := range fis {
		if d.IsDir() || !cfg.IsGoFile(d.Name()) {
			continue
		}
		if d.Type().IsRegular() {
			return true, nil
		}

		// d is a non-directory, non-regular Go-family file.
		// Stat to see if it is a symlink, which we allow.
		if actual := fsys.Actual(filepath.Join(dir, d.Name())); actual != "" {
			fi, err := os.Stat(actual)
			if err == nil && fi.Mode().IsRegular() {
				return true, nil
			}
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}

	// No Go-family files found in directory.
	return false, firstErr
}

// matchLogosWorkspaceRoot handles logos-only wildcard patterns whose
// scan starts at the go.work directory, which contains workspace modules
// but is not inside any of them. Upstream matchLocalDirs rejects such
// patterns before any scan runs, and the per-directory walk skips
// nested modules, so neither path can enumerate the workspace members.
// In logos mode this helper unions the per-module matches instead.
// Plain go never reaches it.
//
// Each member is walked with an absolute sub-pattern through the
// existing search.Match scanning; nothing is registered anywhere.
// It returns true when member walks found directories (handled),
// false when the caller must fall through to the upstream rejection,
// so an empty union is never a silent zero-package match.
func matchLogosWorkspaceRoot(ld *Loader, m *search.Match, modRoots []string, absDir string) bool {
	if !cfg.Logos {
		return false
	}
	if !strings.Contains(m.Pattern(), "...") {
		return false
	}
	if !ld.inWorkspaceMode() {
		return false
	}
	if filepath.Clean(absDir) != filepath.Clean(filepath.Dir(WorkFilePath(ld))) {
		return false
	}

	patternSlash := filepath.ToSlash(m.Pattern())
	pre, suffix, _ := strings.Cut(patternSlash, "...")
	cwd, err := os.Getwd()
	if err != nil {
		m.Errs = append(m.Errs, err)
		return false
	}
	pre = cfg.WorkspacePatternPrefix(cwd, absDir, pre)
	var match func(string) bool
	if filepath.IsAbs(filepath.FromSlash(pre)) {
		// A member is a walk root, not a literal part of the wildcard.
		match = pkgpattern.MatchPattern(filepath.ToSlash(filepath.Clean(pre + "..." + suffix)))
	}

	seen := make(map[string]bool)
	m.Dirs = []string{}
	for _, mr := range modRoots {
		if mr == "" {
			continue
		}
		mr = filepath.Clean(mr)
		var subMatch *search.Match
		if match != nil {
			dir, ok := cfg.WorkspaceMemberScanRoot(absDir, mr, pre)
			if !ok {
				continue
			}
			subMatch = search.NewMatch(m.Pattern())
			subMatch.MatchWorkspaceMember(mr, dir, match)
		} else {
			sub, ok := memberSubPattern(ld, pre, suffix, mr, absDir)
			if !ok {
				continue
			}
			subMatch = search.NewMatch(sub)
			subMatch.MatchDirs([]string{mr})
		}
		m.Errs = append(m.Errs, subMatch.Errs...)
		for _, d := range subMatch.Dirs {
			if !seen[d] {
				seen[d] = true
				m.Dirs = append(m.Dirs, d)
			}
		}
	}
	return len(m.Dirs) > 0
}

// memberSubPattern roots the workspace-root wildcard pre...+...+suffix in
// the member with root mr, keeping the prefix the union must not drop: a
// relative pre names a subtree of every member, while an absolute or
// ..-prefixed pre names one filesystem subtree. An import-path pre keeps
// only the members its module path can name. It reports "" when the
// member cannot contribute.
func memberSubPattern(ld *Loader, pre, suffix, mr, absDir string) (string, bool) {
	var rest string
	if pre == "" || pre == "." || strings.HasPrefix(pre, "./") || pre == ".." || strings.HasPrefix(pre, "../") || strings.HasPrefix(pre, "/") || filepath.IsAbs(filepath.FromSlash(pre)) {
		var ok bool
		rest, ok = cfg.MemberPatternRest(filepath.ToSlash(absDir), mr, pre)
		if !ok {
			return "", false
		}
	} else {
		mp := modulePathForRoot(ld, mr)
		if mp == "" {
			rest = ""
		} else {
			base := strings.TrimSuffix(pre, "/")
			switch {
			case base == "" || mp == base || strings.HasPrefix(mp, base):
				rest = ""
			case strings.HasPrefix(base, mp+"/"):
				rest = strings.TrimPrefix(base, mp+"/")
			default:
				return "", false
			}
		}
	}
	base := filepath.ToSlash(mr)
	if rest != "" {
		base += "/" + rest
	}
	// Clean the built pattern: a trailing slash in the argument must not
	// survive into the matcher, whose names never carry one. The
	// wildcard keeps the shape of the original prefix: when ... starts
	// inside a path component, the member pattern ends in ... so it
	// still matches cmdtool for ./cmd..., instead of narrowing to
	// cmd/... .
	wild := "..."
	if strings.HasSuffix(pre, "/") {
		wild = "/..."
	}
	return filepath.ToSlash(filepath.Clean(base + wild + suffix)), true
}

// modulePathForRoot reports the main-module path whose root is mr, or "".
func modulePathForRoot(ld *Loader, mr string) string {
	for _, mod := range ld.MainModules.Versions() {
		if filepath.Clean(ld.MainModules.ModRoot(mod)) == filepath.Clean(mr) {
			return mod.Path
		}
	}
	return ""
}

// logosCandidates collects directories that hold LoGOs sources and no Go
// files while the resolver looks for a Go provider. dirInModule stays free
// of relaunch side effects; the import trigger fires only when the resolver
// found no Go provider and exactly one module holds such directories: the
// module is the unit, so two packages of one dependency count once.
type logosCandidates struct {
	seen map[string]bool
	mods map[string]bool
	dirs []string
}

// add records dir once, attributed to the module with path mod.
func (c *logosCandidates) add(mod, dir string) {
	if dir == "" || mod == "" {
		return
	}
	key := mod + "\x00" + dir
	if c.seen == nil {
		c.seen = make(map[string]bool)
	}
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	if c.mods == nil {
		c.mods = make(map[string]bool)
	}
	c.mods[mod] = true
	c.dirs = append(c.dirs, dir)
}

// single reports whether exactly one module holds LoGOs-only directories.
func (c *logosCandidates) single() (string, bool) {
	if len(c.mods) == 1 {
		return c.dirs[0], true
	}
	return "", false
}

// logosPatternDirs returns the directories under root whose import path
// (prefix joined with the slash-separated path relative to root) matches
// the ...-style pattern and that hold LoGOs sources and no .go files. It
// mirrors the package walker's eligibility: dot, underscore, and testdata
// trees are skipped, nested modules are skipped, go.mod ignore rules
// apply, and subtrees the pattern cannot match are pruned. Vendor subtrees
// are pruned unless the pattern explicitly names them, as MatchPattern
// does. Only a directory the full pattern matches is returned, so a
// wildcard that matches no package records no candidate.
func logosPatternDirs(root, prefix, pattern string, ignore *search.IgnorePatterns, isLocal bool) []string {
	var dirs []string
	match := pkgpattern.MatchPattern(pattern)
	treeCanMatch := pkgpattern.TreeCanMatchPattern(pattern)
	stack := []string{root}
	for len(stack) > 0 {
		d := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		relSlash := ""
		if d != root {
			rel, err := filepath.Rel(root, d)
			if err != nil {
				continue
			}
			relSlash = filepath.ToSlash(rel)
			_, elem := filepath.Split(d)
			allowVendor := cfg.PatternNamesVendor(pattern)
			if strings.HasPrefix(elem, ".") || strings.HasPrefix(elem, "_") || elem == "testdata" || (elem == "vendor" && !allowVendor) {
				continue
			}
			if isLocal {
				if info, err := os.Stat(filepath.Join(d, "go.mod")); err == nil && !info.IsDir() {
					continue
				}
			}
		}
		name := prefix
		if relSlash != "" {
			name = path.Join(prefix, relSlash)
		}
		if !treeCanMatch(name) {
			continue
		}
		if ignore != nil && relSlash != "" && ignore.ShouldIgnore(relSlash) {
			continue
		}
		if match(name) && cfg.LogosOnlyDir(d) {
			dirs = append(dirs, d)
		}
		fis, err := fsys.ReadDir(d)
		if err != nil {
			continue
		}
		for _, fi := range fis {
			if fi.IsDir() {
				stack = append(stack, filepath.Join(d, fi.Name()))
			}
		}
	}
	return dirs
}

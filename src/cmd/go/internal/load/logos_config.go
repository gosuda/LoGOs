// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package load

import (
	"errors"
	"fmt"
	"go/build"
	"go/parser"
	"go/token"
	"internal/logosfile"
	"path/filepath"
	"slices"
	"strconv"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/logos/capabilities"
	"cmd/go/internal/logos/config"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modload"
	"golang.org/x/mod/module"
)

func checkLogosConfig(ld *modload.Loader, p *Package) {
	if !cfg.Logos || p.Internal.TestmainGo != nil || p.Standard {
		return
	}
	if p.Module == nil {
		return
	}
	if ld != nil && ld.MainModules != nil {
		if !ld.MainModules.Contains(p.Module.Path) {
			return
		}
	} else if !p.Module.Main {
		return
	}
	root := logosConfigRootForPackage(ld, p)
	m := settings.ModuleAt(root)
	if m.Err != nil {
		isNoGo := false
		if p.Error != nil {
			_, isNoGo = errors.AsType[*NoGoError](p.Error.Err)
		}
		if (p.Error == nil || isNoGo) && m.ClaimError() {
			p.Error = &PackageError{Err: m.Err}
			p.Incomplete = true
		}
		return
	}
	for _, files := range [][]string{p.GoFiles, p.CgoFiles, p.TestGoFiles, p.XTestGoFiles} {
		for _, name := range files {
			ext := logosfile.Ext(name)
			if ext == "" {
				continue
			}
			if !slices.Contains(m.File.Project.StrictFiles, ext) {
				if p.Error == nil {
					p.Error = &PackageError{Err: fmt.Errorf("[correctness::extension_not_enabled] %s: extension %s is not enabled by logos.toml strict_files", filepath.Base(name), ext)}
					p.Incomplete = true
				}
				return
			}
		}
	}
}

func MainModuleLinkPolicy(ld *modload.Loader, p *Package) (*config.File, []string, error) {
	root := ""
	if p != nil && p.Internal.TestmainGo != nil {
		for _, q := range p.Internal.Imports {
			if q != nil && (p.ImportPath == q.ImportPath+".test" ||
				q.ForTest != "" && p.ImportPath == q.ForTest+".test" && q.ImportPath == q.ForTest+"_test") {
				p = q
				break
			}
		}
	}
	// A package without module metadata (a named-file build) resolves
	// through the main module containing the working directory.
	if p != nil {
		root = logosConfigRootForPackage(ld, p)
	}
	m := settings.ModuleAt(root)
	if m.Err != nil && p != nil && p.Module == nil {
		// No package claims a malformed logos.toml for named files.
		m = settings.ModuleAt("")
	}
	if m.Err != nil {
		return nil, nil, m.Err
	}
	var mains []string
	if ld != nil && ld.MainModules != nil {
		for _, m := range ld.MainModules.Versions() {
			mains = append(mains, m.Path)
		}
	}
	slices.Sort(mains)
	return m.File, mains, nil
}

func logosConfigRootForPackage(ld *modload.Loader, p *Package) string {
	if p.Module != nil {
		if ld != nil && ld.MainModules != nil {
			if root := ld.MainModules.ModRoot(module.Version{Path: p.Module.Path, Version: p.Module.Version}); root != "" {
				return root
			}
		}
		if p.Module.Main && p.Module.Dir != "" {
			return p.Module.Dir
		}
	}
	return logosConfigRoot(ld)
}

func logosConfigRoot(ld *modload.Loader) string {
	if ld != nil && ld.MainModules != nil && ld.MainModules.Len() > 0 {
		return ld.MainModules.ModRoot(ld.MainModules.ModContainingCWD())
	}
	if cfg.ModulesEnabled {
		if f := modload.FindGoMod(base.Cwd()); f != "" {
			return filepath.Dir(f)
		}
	}
	return ""
}

func checkLogosCgo(ld *modload.Loader, p *Package) {
	if !cfg.Logos || p.Internal.TestmainGo != nil || p.Standard {
		return
	}
	root := ""
	if p.Module == nil {
		// Named source files form the synthetic command-line-arguments
		// package, which has no module metadata. Enforce the main-module
		// policy for it all the same: under the race-runtime exception the
		// build context admits C files, and skipping the check would let
		// `logos run -race main.lgo` compile forbidden C.
		if !p.Internal.CmdlineFiles {
			return
		}
		root = logosConfigRoot(ld)
	} else {
		root = logosConfigRootForPackage(ld, p)
	}
	if root == "" {
		return
	}
	m := settings.ModuleAt(root)
	if !m.Logos() {
		return
	}
	swigCgo := p.UsesSwig() && settings.Current().Cgo.RaceRuntimeOnly
	if !p.UsesCgo() && !swigCgo && !logosCgoHidden(p) {
		return
	}
	if m.Err != nil || m.File == nil {
		return
	}
	allow, msg := m.CgoAllow(cfg.StartupCgoEnabled(), p.ImportPath)
	if allow {
		capabilities.NoteCgoAllowed(p.ImportPath)
		return
	}
	logosDenyCgo(p, msg)
}

func logosCgoHidden(p *Package) bool {
	if p.UsesCgo() || p.Internal.Build == nil {
		return false
	}
	if p.Error == nil {
		return false
	}
	if _, ok := errors.AsType[*NoGoError](p.Error.Err); !ok {
		return false
	}
	// A file only hides behind cgo when enabling cgo would admit it: the
	// file must satisfy every build constraint under a context with cgo
	// turned on (a `//go:build cgo && custom` file stays excluded while
	// custom is unset) and import "C". Context.MatchFile never applies the
	// cgo rule itself, so both halves are needed; AllTags only records
	// consulted tags, not matched ones.
	cgoOn := cfg.BuildContext
	cgoOn.CgoEnabled = true
	for _, name := range p.IgnoredGoFiles {
		matched, err := cgoOn.MatchFile(p.Dir, name)
		if err != nil || !matched {
			continue
		}
		if logosFileImportsC(p.Dir, name) {
			return true
		}
	}
	return false
}

// logosFileImportsC reports whether the named Go-family source file in dir
// imports "C". It reads through cmd/go/internal/fsys, the overlay-aware
// file system the rest of loading reads, so an overlaid replacement is
// judged by its effective content rather than the file on disk. A parse
// failure reads as no import, matching how loading treats unreadable
// files.
func logosFileImportsC(dir, name string) bool {
	path := filepath.Join(dir, name)
	src, err := fsys.ReadFile(path)
	if err != nil {
		return false
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), path, src, parser.ImportsOnly)
	if err != nil || parsed == nil {
		return false
	}
	// ImportDir never admits a `package documentation` file, so cgo cannot be
	// what hides it.
	if parsed.Name.Name == "documentation" {
		return false
	}
	for _, imp := range parsed.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err == nil && path == "C" {
			return true
		}
	}
	return false
}

func logosDenyCgo(p *Package, msg string) {
	if p.Error != nil {
		if _, ok := errors.AsType[*NoGoError](p.Error.Err); !ok {
			return
		}
	}
	p.Error = &PackageError{Err: errors.New(msg)}
	p.Incomplete = true
}

func logosBuildContextFor(importPath string) build.Context {
	ctxt := cfg.BuildContext
	if !settings.Current().Cgo.RaceRuntimeOnly {
		return ctxt
	}
	switch importPath {
	case "net":
		tags := ctxt.BuildTags
		switch {
		case slices.Contains(tags, "netgo") && slices.Contains(tags, "netcgo"):
		case slices.Contains(tags, "netcgo"):
			swapped := slices.Clone(tags)
			swapped = slices.DeleteFunc(swapped, func(t string) bool { return t == "netcgo" })
			ctxt.BuildTags = append(swapped, "netgo")
		case !slices.Contains(tags, "netgo"):
			ctxt.BuildTags = append(slices.Clone(tags), "netgo")
		}
	case "os/user":
		if !slices.Contains(ctxt.BuildTags, "osusergo") {
			ctxt.BuildTags = append(slices.Clone(ctxt.BuildTags), "osusergo")
		}
	}
	return ctxt
}

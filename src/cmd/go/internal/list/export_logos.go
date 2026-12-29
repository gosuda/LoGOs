// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package list

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/load"
	"cmd/go/internal/work"
	"cmd/internal/logosowned"
)

var logosVariantDirs map[*load.Package]string
var logosPrepared map[*load.Package][]logosLoweredFile

// logosNativeExports keeps the native archive of each package whose
// published export was replaced by a lowered rebuild. Hint compilation
// reads the original .lgo sources, which need the comptime declarations
// the lowered archives retire.
var logosNativeExports map[*load.Package]string

// logosNeedPublishedLoweredExports reports whether the caller requested any
// field (such as Export, BuildID, CompiledGoFiles, Imports, or ImportMap) that
// depends on persisting rebased lowered .go files into $GOCACHE/logos-lowered
// and rebuilding pure-Go lowered export archives. Narrowed JSON queries such
// as `logos lsp` only consume LogosFiles, LogosHints, LogosDiags, and Error,
// so skipping lowered persistence and the second BuildLogosExports graph avoids
// both duplicate compilation and dead keystroke files in logos-lowered/.
func logosNeedPublishedLoweredExports() bool {
	if logosImplicitExport || !listJson {
		return true
	}
	return listJsonFields.needAny("Export", "BuildID", "CompiledGoFiles", "Imports", "ImportMap")
}

func logosStageDir(p *load.Package, stage string) string {
	if dir := logosVariantDirs[p]; dir != "" {
		return dir
	}
	path, _, _ := strings.Cut(p.ImportPath, " [")
	return filepath.Join(stage, filepath.FromSlash(path))
}

func logosSeparateStages(pkgs []*load.Package) {
	if logosStage == "" {
		return
	}
	if logosVariantDirs == nil {
		logosVariantDirs = make(map[*load.Package]string)
	}
	for _, p := range load.PackageList(pkgs) {
		if !p.Internal.LogosEject || p.Desc() == p.ImportPath {
			continue
		}
		dir := filepath.Join(logosStage, filepath.FromSlash(p.Desc()))
		flags := slices.Clone(p.Internal.Gcflags)
		for i, flag := range flags {
			if strings.HasPrefix(flag, "-logos.eject=") {
				flags[i] = "-logos.eject=" + dir
				logosVariantDirs[p] = dir
			}
		}
		p.Internal.Gcflags = flags
	}
}

func logosCollectRequests(p *load.Package) error {
	path := filepath.Join(logosStageDir(p, logosStage), logosowned.FileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading logos-owned helpers %s: %w", path, err)
	}
	reqs, err := logosowned.Decode(data)
	if err != nil {
		return fmt.Errorf("decoding logos-owned helpers %s: %w", path, err)
	}
	if len(reqs) == 0 {
		return nil
	}
	owners := make(map[string]*load.Package)
	for _, dep := range load.PackageList([]*load.Package{p}) {
		owners[dep.ImportPath] = dep
	}
	for _, req := range reqs {
		owner := owners[req.Owner]
		if owner == nil || owner.Name != req.Package {
			return fmt.Errorf("%s: no owner for logos-owned helper %s in %s", p.Desc(), req.ID, req.Owner)
		}
		logosOwnedReqs[owner] = append(logosOwnedReqs[owner], req)
	}
	return nil
}

func logosExportError(p *load.Package, err error) {
	if !*listE {
		base.Fatalf("logos list: %v", err)
	}
	p.Error = &load.PackageError{Err: err}
	p.Incomplete = true
	p.CompiledGoFiles = nil
	p.Export, p.BuildID = "", ""
}

func logosPropagateIncomplete(pkgs []*load.Package) {
	for _, p := range load.PackageList(pkgs) {
		if p.Error != nil {
			p.Incomplete = true
			continue
		}
		if p.Incomplete {
			continue
		}
		for _, dep := range p.Internal.Imports {
			if dep.Incomplete || dep.Error != nil {
				p.Incomplete = true
				break
			}
		}
	}
}

func logosPrepareExports(ctx context.Context, b *work.Builder, pkgs []*load.Package) {
	if logosStage == "" || !*listExport {
		return
	}
	logosPrepared = make(map[*load.Package][]logosLoweredFile)
	logosOwnedReqs = make(map[*load.Package][]logosowned.Request)
	logosNativeExports = make(map[*load.Package]string)
	graph := load.PackageList(pkgs)
	for _, p := range graph {
		if logosPublishLowered(p) {
			if err := logosCollectRequests(p); err != nil {
				logosExportError(p, err)
			}
		}
	}
	needPublishedExports := logosNeedPublishedLoweredExports()
	if logosImplicitExport || !needPublishedExports {
		graph = pkgs
	}
	var owners []*load.Package
	rebuilt := make(map[*load.Package]*load.Package)
	for _, p := range graph {
		if p.Incomplete || p.Error != nil {
			continue
		}
		publish := logosPublishLowered(p)
		original := p.CompiledGoFiles
		if publish {
			if _, ok := logosPrepared[p]; ok {
				continue
			}
			if needPublishedExports {
				p.CompiledGoFiles = slices.Clone(original)
			}
			files, err := logosFiles(p, logosStage)
			if err != nil {
				logosExportError(p, err)
				continue
			}
			logosPrepared[p] = files
			if needPublishedExports {
				if err := logosLoweredImports(p, original); err != nil {
					logosExportError(p, err)
					continue
				}
			}
		}
		if logosImplicitExport || !needPublishedExports {
			continue
		}
		var imports []*load.Package
		for i, dep := range p.Internal.Imports {
			if replacement := rebuilt[dep]; replacement != nil {
				if imports == nil {
					imports = slices.Clone(p.Internal.Imports)
				}
				imports[i] = replacement
			}
		}
		if imports == nil && len(p.CompiledGoFiles) == len(original) {
			continue
		}
		owner := *p
		owner.Export, owner.BuildID = "", ""
		if imports != nil {
			owner.Internal.Imports = imports
		}
		if publish {
			owner.Internal.LogosEject = false
			owner.Internal.Gcflags = slices.DeleteFunc(slices.Clone(p.Internal.Gcflags), func(flag string) bool {
				return strings.HasPrefix(flag, "-logos.eject=") || strings.HasPrefix(flag, "-logos.eject_importpath=") || strings.HasPrefix(flag, "-logos.eject_visiblefrom=")
			})
			owner.GoFiles = logosExportGoFiles(p, original)
		}
		owners = append(owners, &owner)
		rebuilt[p] = &owner
	}
	if len(owners) == 0 {
		return
	}
	if err := b.BuildLogosExports(ctx, owners); err != nil {
		base.Fatal(err)
	}
	for p, owner := range rebuilt {
		if owner.Error != nil {
			logosExportError(p, owner.Error)
		} else if owner.Export == "" {
			logosExportError(p, fmt.Errorf("%s: missing lowered export data", p.Desc()))
		} else {
			logosNativeExports[p] = p.Export
			p.Export, p.BuildID = owner.Export, owner.BuildID
		}
	}
}

func logosLoweredImports(p *load.Package, original []string) error {
	needed := make(map[string]bool)
	for i, path := range p.CompiledGoFiles {
		if i < len(original) && path == original[i] {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("reading lowered imports for %s: %w", p.Desc(), err)
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return fmt.Errorf("reading import %s in %s: %w", spec.Path.Value, path, err)
			}
			needed[name] = true
		}
	}
	for _, dep := range p.Internal.Imports {
		delete(needed, dep.ImportPath)
	}
	if len(needed) == 0 {
		return nil
	}
	// Resolve against this variant's closure, not a global import-path index.
	// The edges are published in Imports via CompiledImports, and rebuilt
	// owners pick up the replacement export of each added dependency.
	var added []*load.Package
	for _, dep := range load.PackageList(p.Internal.Imports) {
		if needed[dep.ImportPath] {
			added = append(added, dep)
			delete(needed, dep.ImportPath)
		}
	}
	slices.SortFunc(added, func(a, b *load.Package) int { return strings.Compare(a.ImportPath, b.ImportPath) })
	p.Internal.Imports = append(slices.Clip(p.Internal.Imports), added...)
	compiled := slices.Clip(p.Internal.CompiledImports)
	for _, dep := range added {
		compiled = append(compiled, dep.ImportPath)
	}
	p.Internal.CompiledImports = compiled
	return nil
}

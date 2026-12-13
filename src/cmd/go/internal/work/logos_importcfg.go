// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"io"
	"slices"
	"strings"
	"sync"

	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
)

func logosBuiltPackage(a1 *Action) bool {
	if a1 == nil || a1.Package == nil || a1.Package.ImportPath == "" {
		return false
	}
	if a1.built == "" || strings.HasPrefix(a1.built, "DO NOT USE") {
		return false
	}
	return true
}

func logosImportDependency(a *Action) bool {
	if a == nil {
		return false
	}
	switch a.Mode {
	case "build check cache", "cover", "collect cgo", "install header", "preprocess PGO profile":
		return false
	}
	return true
}

func logosSynthOwner(p *load.Package) bool {
	if p.IsLogos() {
		return true
	}
	if p.ImportPath != "simd" && p.ImportPath != load.SimdBridgePkg {
		return false
	}
	return cfg.Experiment != nil && cfg.Experiment.SIMD &&
		(cfg.Goarch == "amd64" || cfg.Goarch == "arm64" || cfg.Goarch == "wasm")
}

func logosCanSynthesizeImports(a *Action) bool {
	if a == nil || a.Package == nil || cfg.BuildN || len(a.Deps) == 0 {
		return false
	}
	if a.noSynthOwners && !slices.ContainsFunc(a.Deps, func(d *Action) bool {
		return d != nil && d.Package != nil && d.Package.ImportPath != "" && !d.Package.Standard && !logosBuiltPackage(d)
	}) {
		return false
	}
	for _, direct := range a.Deps {
		if !logosImportDependency(direct) {
			continue
		}
		for _, transitive := range direct.Deps {
			if logosImportDependency(transitive) {
				return true
			}
		}
	}
	return false
}

func logosIndexDirectImports(a *Action, have map[string]struct{}) map[string]struct{} {
	have[a.Package.ImportPath] = struct{}{}
	for _, a1 := range a.Deps {
		if logosBuiltPackage(a1) {
			have[a1.Package.ImportPath] = struct{}{}
		}
	}
	var missingDirect map[string]struct{}
	for _, a1 := range a.Deps {
		if a1 == nil || a1.Package == nil || a1.Package.ImportPath == "" || a1.Package.Standard {
			continue
		}
		if _, ok := have[a1.Package.ImportPath]; ok {
			continue
		}
		if missingDirect == nil {
			missingDirect = make(map[string]struct{})
		}
		missingDirect[a1.Package.ImportPath] = struct{}{}
	}
	return missingDirect
}

func logosSynthImports(a *Action) []*Action {
	if !logosCanSynthesizeImports(a) {
		return nil
	}
	all := a.Package.IsLogos()
	return logosCollectSynthImports(a, func(p *load.Package) bool {
		return all || logosSynthOwner(p)
	})
}

type logosImportIndex struct {
	have map[string]struct{}
	seen map[*Action]struct{}
}

var logosImportIndices sync.Pool

func logosCollectSynthImports(a *Action, needed func(*load.Package) bool) []*Action {
	const maxPooledImports = 256
	size := len(a.Deps) + 1
	var index *logosImportIndex
	if size <= maxPooledImports {
		index, _ = logosImportIndices.Get().(*logosImportIndex)
	}
	if index == nil {
		index = &logosImportIndex{
			have: make(map[string]struct{}, size),
			seen: make(map[*Action]struct{}, size),
		}
	}
	have, seen := index.have, index.seen
	missingDirect := logosIndexDirectImports(a, have)
	seen[a] = struct{}{}
	var extra []*Action
	var walk func(a1 *Action)
	walk = func(a1 *Action) {
		if !logosImportDependency(a1) {
			return
		}
		if _, ok := seen[a1]; ok {
			return
		}
		seen[a1] = struct{}{}
		if logosBuiltPackage(a1) {
			p1 := a1.Package
			if _, ok := have[p1.ImportPath]; !ok {
				have[p1.ImportPath] = struct{}{}
				_, isMissingDirect := missingDirect[p1.ImportPath]
				if (isMissingDirect && !p1.Standard) || needed(p1) {
					extra = append(extra, a1)
				}
			}
		}
		for _, a2 := range a1.Deps {
			walk(a2)
		}
	}
	for _, a1 := range a.Deps {
		walk(a1)
	}
	if max(size, len(have), len(seen)) <= maxPooledImports {
		clear(have)
		clear(seen)
		logosImportIndices.Put(index)
	}
	slices.SortFunc(extra, func(x, y *Action) int {
		return strings.Compare(x.Package.ImportPath, y.Package.ImportPath)
	})
	return extra
}

func writeLogosSynthImportCfg(w io.Writer, synth []*Action) {
	var line []byte
	for _, a1 := range synth {
		line = append(line[:0], "packagefile "...)
		line = append(line, a1.Package.ImportPath...)
		line = append(line, '=')
		line = append(line, a1.built...)
		line = append(line, '\n')
		w.Write(line)
	}
}

func writeLogosSynthActionID(h io.Writer, synth []*Action) {
	var line []byte
	for _, a1 := range synth {
		line = append(line[:0], "synthimport "...)
		line = append(line, a1.Package.ImportPath...)
		line = append(line, ' ')
		line = append(line, contentID(a1.buildID)...)
		line = append(line, '\n')
		h.Write(line)
	}
}

func logosSynthImportCfg(w io.Writer, a *Action) {
	writeLogosSynthImportCfg(w, logosSynthImports(a))
}

func logosSynthActionID(h io.Writer, a *Action) {
	writeLogosSynthActionID(h, logosSynthImports(a))
}

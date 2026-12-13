// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"fmt"
	"io"
	"slices"
	"strings"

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

func logosCanSynthesizeImports(a *Action) bool {
	if a == nil || a.Package == nil || cfg.BuildN || len(a.Deps) == 0 {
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
	simd := cfg.Experiment != nil && cfg.Experiment.SIMD &&
		(cfg.Goarch == "amd64" || cfg.Goarch == "arm64" || cfg.Goarch == "wasm")
	return logosCollectSynthImports(a, func(p *load.Package) bool {
		return all || p.IsLogos() || simd && (p.ImportPath == "simd" || p.ImportPath == load.SimdBridgePkg)
	})
}

func logosCollectSynthImports(a *Action, needed func(*load.Package) bool) []*Action {
	have := make(map[string]struct{}, len(a.Deps)+1)
	missingDirect := logosIndexDirectImports(a, have)
	seen := make(map[*Action]struct{}, len(a.Deps)+1)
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
	slices.SortFunc(extra, func(x, y *Action) int {
		return strings.Compare(x.Package.ImportPath, y.Package.ImportPath)
	})
	return extra
}

func writeLogosSynthImportCfg(w io.Writer, synth []*Action) {
	for _, a1 := range synth {
		fmt.Fprintf(w, "packagefile %s=%s\n", a1.Package.ImportPath, a1.built)
	}
}

func writeLogosSynthActionID(h io.Writer, synth []*Action) {
	for _, a1 := range synth {
		fmt.Fprintf(h, "synthimport %s %s\n", a1.Package.ImportPath, contentID(a1.buildID))
	}
}

func logosSynthImportCfg(w io.Writer, a *Action) {
	writeLogosSynthImportCfg(w, logosSynthImports(a))
}

func logosSynthActionID(h io.Writer, a *Action) {
	writeLogosSynthActionID(h, logosSynthImports(a))
}

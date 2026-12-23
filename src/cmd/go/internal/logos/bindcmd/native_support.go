// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"

	"golang.org/x/mod/modfile"
)

func toolchainForTarget(ctx context.Context, goos, goarch string, args ...string) (*exec.Cmd, error) {
	exe, err := toolchainExe()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Args[0] = "logos"
	env := cfg.SelfEnv(os.Environ())
	drops := append([]string{"GOFLAGS"}, unchangedCompilerEnv()...)
	env = withoutEnv(env, drops...)
	goflags, err := sourceSelectionGOFLAGSNormalized()
	if err != nil {
		return nil, fmt.Errorf("normalizing source overlay: %w", err)
	}
	env = append(env, "GOFLAGS="+goflags, "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=1")
	if goos == "android" {
		env = append(env, "GOARM=7")
	}
	cmd.Env = env
	return cmd, nil
}

type bindOverlayJSON struct {
	Replace map[string]string
}

var normalizedOverlayFiles = map[string]string{}

func bindOverlayPath(flags []string) (string, bool) {
	var path string
	present := false
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f == "-overlay" || f == "--overlay" {
			present = true
			path = ""
			if i+1 < len(flags) {
				path = flags[i+1]
				i++
			}
			continue
		}
		for _, pfx := range []string{"-overlay=", "--overlay="} {
			if rest, ok := strings.CutPrefix(f, pfx); ok {
				present = true
				path = rest
			}
		}
	}
	return path, present
}

func initBindOverlay() error {
	path, present := bindOverlayPath(base.GOFLAGS())
	if !present || path == "" {
		return nil
	}
	normalized, err := normalizeBindOverlay(path)
	if err != nil {
		return err
	}
	fsys.OverlayFile = normalized
	return fsys.Init()
}

func normalizeBindOverlay(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if cached := normalizedOverlayFiles[absPath]; cached != "" {
		return cached, nil
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", err
	}
	var rawOverlay struct {
		Replace json.RawMessage
	}
	if err := json.Unmarshal(data, &rawOverlay); err != nil {
		return "", err
	}
	type replacement struct {
		from string
		to   string
	}
	var replacements []replacement
	if len(rawOverlay.Replace) != 0 && string(rawOverlay.Replace) != "null" {
		dec := json.NewDecoder(bytes.NewReader(rawOverlay.Replace))
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '{' {
			return "", fmt.Errorf("overlay Replace is not a JSON object")
		}
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				return "", err
			}
			from, ok := tok.(string)
			if !ok {
				return "", fmt.Errorf("overlay Replace key is not a string")
			}
			var to string
			if err := dec.Decode(&to); err != nil {
				return "", err
			}
			replacements = append(replacements, replacement{from: from, to: to})
		}
		tok, err = dec.Token()
		if err != nil {
			return "", err
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '}' {
			return "", fmt.Errorf("overlay Replace object is malformed")
		}
	}
	normalized := bindOverlayJSON{Replace: make(map[string]string, len(replacements))}
	seen := make(map[string]string, len(replacements))
	for _, repl := range replacements {
		from := repl.from
		if from == "" {
			return "", fmt.Errorf("empty string key in overlay map")
		}
		originalFrom := from
		if !filepath.IsAbs(from) {
			from, err = filepath.Abs(from)
			if err != nil {
				return "", err
			}
		}
		from = filepath.Clean(from)
		if old, ok := seen[from]; ok {
			return "", fmt.Errorf("duplicate paths %s and %s in overlay map", old, originalFrom)
		}
		seen[from] = originalFrom
		to := repl.to
		if to != "" && !filepath.IsAbs(to) {
			to, err = filepath.Abs(to)
			if err != nil {
				return "", err
			}
		}
		normalized.Replace[from] = to
	}
	data, err = json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "logos-bind-overlay-*.json")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	normalizedOverlayFiles[absPath] = name
	return name, nil
}

func normalizeOverlayFlags(flags []string) ([]string, error) {
	path, present := bindOverlayPath(flags)
	if !present || path == "" {
		return slices.Clone(flags), nil
	}
	normalized, err := normalizeBindOverlay(path)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(flags))
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f == "-overlay" || f == "--overlay" {
			if i+1 < len(flags) {
				i++
			}
			continue
		}
		overlay := false
		for _, pfx := range []string{"-overlay=", "--overlay="} {
			if _, ok := strings.CutPrefix(f, pfx); ok {
				overlay = true
			}
		}
		if !overlay {
			out = append(out, f)
		}
	}
	return append(out, "-overlay="+normalized), nil
}

func cleanupNormalizedOverlays() {
	for original, normalized := range normalizedOverlayFiles {
		_ = os.Remove(normalized)
		delete(normalizedOverlayFiles, original)
	}
}

func sourceSelectionGOFLAGSNormalized() (string, error) {
	flags, err := normalizeOverlayFlags(base.GOFLAGS())
	if err != nil {
		return "", err
	}
	return sourceSelectionFromGOFLAGS(flags), nil
}

func hasGoDebugDefault(wf *modfile.WorkFile) bool {
	for _, gd := range wf.Godebug {
		if gd.Key == "default" {
			return true
		}
	}
	return false
}

func checkAndImporter(pkgs []*listedPackage, goarch string) (*listedPackage, *types.Package, types.Importer, error) {
	exports := map[string]string{}
	var named []*listedPackage
	for _, p := range pkgs {
		exports[p.ImportPath] = p.Export
		if !p.DepOnly {
			named = append(named, p)
		}
	}
	if len(named) != 1 {
		return nil, nil, nil, fmt.Errorf("expected one package, found %d", len(named))
	}
	pkg := named[0]
	if pkg.Name == "main" || pkg.Module == nil || !pkg.Module.Main {
		return nil, nil, nil, fmt.Errorf("%s cannot be bound: it must be a library package of a main module", pkg.ImportPath)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range pkg.CompiledGoFiles {
		if !filepath.IsAbs(name) {
			name = filepath.Join(pkg.Dir, name)
		}
		data, err := fsys.ReadFile(name)
		if err != nil {
			return nil, nil, nil, err
		}
		f, err := parser.ParseFile(fset, name, data, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, nil, err
		}
		files = append(files, f)
	}
	gc := importer.ForCompiler(fset, "gc", func(importPath string) (io.ReadCloser, error) {
		file := exports[importPath]
		if file == "" {
			return nil, fmt.Errorf("no export data for %s", importPath)
		}
		return os.Open(file)
	})
	sizes := types.SizesFor("gc", goarch)
	if sizes == nil {
		return nil, nil, nil, fmt.Errorf("unknown target architecture %s", goarch)
	}
	imp := mappedImporter{gc, pkg.ImportMap}
	conf := types.Config{Importer: imp, Sizes: sizes}
	typed, err := conf.Check(pkg.ImportPath, fset, files, nil)
	return pkg, typed, imp, err
}

type mappedImporter struct {
	types.Importer
	paths map[string]string
}

func (m mappedImporter) Import(importPath string) (*types.Package, error) {
	if mapped := m.paths[importPath]; mapped != "" {
		importPath = mapped
	}
	return m.Importer.Import(importPath)
}

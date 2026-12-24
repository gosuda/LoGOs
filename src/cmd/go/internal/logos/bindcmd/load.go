// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/importer"
	"go/token"
	"go/types"
	"internal/logosfile"
	"io"
	"os"
	"slices"
)

const logosMemberName = factsMember

type listedPackage struct {
	ImportPath      string
	Name            string
	Dir             string
	Export          string
	Standard        bool
	DepOnly         bool
	GoFiles         []string
	CompiledGoFiles []string
	ImportMap       map[string]string
	Module          *struct {
		Path string
		Dir  string
		Main bool
	}
}

type packageFacts = logosPkgFacts

type privacyCategory struct {
	apiType      string
	reason       string
	extraReasons []string
}

func (c privacyCategory) allReasons() []string {
	if len(c.extraReasons) == 0 {
		if c.reason == "" {
			return nil
		}
		return []string{c.reason}
	}
	out := make([]string, 0, 1+len(c.extraReasons))
	if c.reason != "" {
		out = append(out, c.reason)
	}
	out = append(out, c.extraReasons...)
	return out
}

type loadedPackage struct {
	importPath     string
	pkg            *types.Package
	importer       types.Importer
	factsByPkg     map[string]*packageFacts
	sensitiveByPkg map[string]*sensitiveSet
	roots          []string
	privacy        []privacyCategory
}

func (l *loadedPackage) facts(pkgPath string) *packageFacts {
	if l == nil {
		return nil
	}
	return l.factsByPkg[pkgPath]
}

func (l *loadedPackage) sensitive(pkgPath string) *sensitiveSet {
	if l == nil {
		return nil
	}
	return l.sensitiveByPkg[pkgPath]
}

func loadSlice(ctx context.Context, pattern string, sl sliceSpec) (*loadedPackage, error) {
	pkgs, err := listPackages(ctx, pattern, sl)
	if err != nil {
		return nil, err
	}
	exports := make(map[string]string, len(pkgs))
	factsByPkg := make(map[string]*packageFacts, len(pkgs))
	sensitiveByPkg := make(map[string]*sensitiveSet)
	var named []*listedPackage
	var roots []string
	hasBootTime := true
	var hasFileTimestamp bool
	var hasDiskSpace bool

	for _, p := range pkgs {
		if p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
		if !p.DepOnly {
			named = append(named, p)
		}
		if p.Module != nil && p.Module.Main && !slices.Contains(roots, p.Module.Dir) {
			roots = append(roots, p.Module.Dir)
		}
		if p.Standard && (p.ImportPath == "os" || p.ImportPath == "time") {
			hasFileTimestamp = true
		}
		if packageReachesDiskSpaceAPI(p) {
			hasDiskSpace = true
		}
		if !p.Standard && p.Dir != "" && len(p.GoFiles) > 0 {
			sens, err := scanSensitiveDirectives(p.Dir, p.GoFiles)
			if err != nil {
				return nil, fmt.Errorf("scanning directives for %s: %w", p.ImportPath, err)
			}
			if sens != nil {
				sensitiveByPkg[p.ImportPath] = sens
			}
		}
		pf, err := loadPackageFacts(p)
		if err != nil {
			return nil, fmt.Errorf("reading facts for %s: %w", p.ImportPath, err)
		}
		factsByPkg[p.ImportPath] = pf
	}

	if len(named) != 1 {
		return nil, fmt.Errorf("expected one package for %q, found %d", pattern, len(named))
	}
	target := named[0]
	if target.Name == "main" || target.Module == nil || !target.Module.Main {
		return nil, fmt.Errorf("%s cannot be bound: it must be a library package of a main module", target.ImportPath)
	}
	if target.Export == "" {
		return nil, fmt.Errorf("%s produced no compiler export archive", target.ImportPath)
	}

	fset := token.NewFileSet()
	gcImporter := importer.ForCompiler(fset, "gc", func(importPath string) (io.ReadCloser, error) {
		file := exports[importPath]
		if file == "" {
			return nil, fmt.Errorf("no export data for %s", importPath)
		}
		return os.Open(file)
	})
	typed, err := gcImporter.Import(target.ImportPath)
	if err != nil {
		return nil, fmt.Errorf("importing %s: %w", target.ImportPath, err)
	}

	var privacy []privacyCategory
	if hasBootTime {
		privacy = append(privacy, privacyCategory{
			apiType: privacyCatSystemBootTime,
			reason:  "35F9.1",
		})
	}
	if hasFileTimestamp {
		privacy = append(privacy, privacyCategory{
			apiType: privacyCatFileTimestamp,
			reason:  "C617.1",
		})
	}
	if hasDiskSpace {
		privacy = append(privacy, privacyCategory{
			apiType: privacyCatDiskSpace,
			reason:  "E174.1",
		})
	}

	return &loadedPackage{
		importPath:     target.ImportPath,
		pkg:            typed,
		importer:       gcImporter,
		factsByPkg:     factsByPkg,
		sensitiveByPkg: sensitiveByPkg,
		roots:          roots,
		privacy:        privacy,
	}, nil
}

func listPackages(ctx context.Context, pattern string, sl sliceSpec) ([]*listedPackage, error) {
	cmd, err := toolchain(ctx, sl, "list", "-deps", "-export",
		"-json=ImportPath,Name,Dir,Export,Standard,DepOnly,GoFiles,Module", pattern)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("loading %s for %s: %w", pattern, sl.name, err)
	}
	var pkgs []*listedPackage
	for dec := json.NewDecoder(&stdout); ; {
		p := new(listedPackage)
		err := dec.Decode(p)
		if errors.Is(err, io.EOF) {
			return pkgs, nil
		}
		if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
}

func loadPackageFacts(p *listedPackage) (*packageFacts, error) {
	hasLogosSource := slices.ContainsFunc(p.GoFiles, logosfile.Is)
	if p.Standard || p.Export == "" {
		return &packageFacts{isLogos: hasLogosSource}, nil
	}
	data, err := os.ReadFile(p.Export)
	if err != nil {
		return nil, err
	}
	raw, ok, err := extractArchiveMember(data, logosMemberName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &packageFacts{isLogos: hasLogosSource}, nil
	}
	return parseLogosFacts(raw, hasLogosSource)
}

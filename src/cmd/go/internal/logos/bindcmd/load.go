// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"cmp"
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
	"strconv"
	"strings"
)

const (
	arMagic         = "!<arch>\n"
	arHeaderSize    = 60
	logosMemberName = "__.LOGOS"
)

type listedPackage struct {
	ImportPath string
	Name       string
	Dir        string
	Export     string
	Standard   bool
	DepOnly    bool
	GoFiles    []string
	Module     *struct {
		Path string
		Dir  string
		Main bool
	}
}

type unionVariantFact struct {
	index  int
	member string
}

type packageFacts struct {
	isLogos    bool
	opts       map[string]map[string]bool
	unions     map[string][]string
	bareUnions map[string]bool
}

func (f *packageFacts) hasOpt(object, path string) bool {
	if f == nil || !f.isLogos {
		return false
	}
	return f.opts[object][path]
}

type privacyCategory struct {
	apiType string
	reason  string
}

type loadedPackage struct {
	importPath string
	pkg        *types.Package
	importer   types.Importer
	factsByPkg map[string]*packageFacts
	roots      []string
	privacy    []privacyCategory
}

func (l *loadedPackage) facts(pkgPath string) *packageFacts {
	if l == nil {
		return nil
	}
	return l.factsByPkg[pkgPath]
}

func loadSlice(ctx context.Context, pattern string, sl sliceSpec) (*loadedPackage, error) {
	pkgs, err := listPackages(ctx, pattern, sl)
	if err != nil {
		return nil, err
	}
	exports := make(map[string]string, len(pkgs))
	factsByPkg := make(map[string]*packageFacts, len(pkgs))
	var named []*listedPackage
	var roots []string
	hasBootTime := true
	var hasFileTimestamp bool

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
			apiType: "NSPrivacyAccessedAPICategorySystemBootTime",
			reason:  "35F9.1",
		})
	}
	if hasFileTimestamp {
		privacy = append(privacy, privacyCategory{
			apiType: "NSPrivacyAccessedAPICategoryFileTimestamp",
			reason:  "C617.1",
		})
	}

	return &loadedPackage{
		importPath: target.ImportPath,
		pkg:        typed,
		importer:   gcImporter,
		factsByPkg: factsByPkg,
		roots:      roots,
		privacy:    privacy,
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
	raw, ok, err := readArchiveMember(p.Export, logosMemberName)
	if err != nil {
		return nil, err
	}
	if !ok {
		return &packageFacts{isLogos: hasLogosSource}, nil
	}
	return parseLogosFacts(raw, hasLogosSource)
}

func readArchiveMember(archivePath, want string) ([]byte, bool, error) {
	f, err := os.Open(archivePath)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	size := info.Size()
	if size < int64(len(arMagic)+arHeaderSize) {
		return nil, false, nil
	}
	var magic [len(arMagic)]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return nil, false, err
	}
	if string(magic[:]) != arMagic {
		return nil, false, nil
	}

	offset := int64(len(arMagic))
	for offset+arHeaderSize <= size {
		var hdr [arHeaderSize]byte
		if _, err := io.ReadFull(f, hdr[:]); err != nil {
			return nil, false, err
		}
		if hdr[58] != '`' || hdr[59] != '\n' {
			return nil, false, nil
		}
		offset += arHeaderSize
		name := strings.TrimSuffix(strings.TrimSpace(string(hdr[:16])), "/")
		msize, err := strconv.ParseInt(strings.TrimSpace(string(hdr[48:58])), 10, 64)
		if err != nil || msize < 0 || offset+msize > size {
			return nil, false, nil
		}
		if name == want {
			data := make([]byte, msize)
			if _, err := io.ReadFull(f, data); err != nil {
				return nil, false, err
			}
			return data, true, nil
		}
		skip := msize + (msize & 1)
		if offset+skip > size {
			skip = msize
		}
		if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
			return nil, false, err
		}
		offset += skip
	}
	return nil, false, nil
}

// parseLogosFacts extracts option qualifier paths, closed-union member tables,
// and Go/LoGOs language provenance from a __.LOGOS archive member while
// skipping length-prefixed record payloads (constfn, constmap, default, jsonkey).
func parseLogosFacts(data []byte, hasLogosSource bool) (*packageFacts, error) {
	pf := &packageFacts{
		isLogos:    hasLogosSource,
		opts:       map[string]map[string]bool{},
		unions:     map[string][]string{},
		bareUnions: map[string]bool{},
	}
	byUnion := map[string][]unionVariantFact{}
	hasAnyFact := false
	langGo := false

	rest := data
	lineNum := 0
	for len(rest) > 0 {
		nl := bytes.IndexByte(rest, '\n')
		var line string
		if nl < 0 {
			line = string(rest)
			rest = nil
		} else {
			line = string(rest[:nl])
			rest = rest[nl+1:]
		}
		lineNum++
		if line == "" || lineNum <= 2 {
			continue
		}
		hasAnyFact = true
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}

		if bodyLen, hasBody, err := factPayloadLength(fields); err != nil {
			return nil, err
		} else if hasBody {
			if bodyLen < 0 || bodyLen > len(rest) {
				return nil, fmt.Errorf("corrupt __.LOGOS payload on line %d", lineNum)
			}
			rest = rest[bodyLen:]
			if len(rest) > 0 && rest[0] == '\n' {
				rest = rest[1:]
			}
			continue
		}

		switch fields[0] {
		case "lang":
			if len(fields) == 2 && fields[1] == "go" {
				langGo = true
			}
		case "opt":
			if len(fields) == 3 {
				if pf.opts[fields[1]] == nil {
					pf.opts[fields[1]] = map[string]bool{}
				}
				pf.opts[fields[1]][fields[2]] = true
			}
		case "unionbare":
			if len(fields) == 2 {
				pf.bareUnions[fields[1]] = true
			}
		case "unionmember":
			if len(fields) == 4 {
				idx, err := strconv.Atoi(fields[2])
				if err != nil {
					return nil, fmt.Errorf("invalid unionmember index %q", fields[2])
				}
				byUnion[fields[1]] = append(byUnion[fields[1]], unionVariantFact{index: idx, member: fields[3]})
			}
		}
	}

	if hasAnyFact && !langGo {
		pf.isLogos = true
	}
	if langGo {
		pf.isLogos = false
	}
	for uName, list := range byUnion {
		slices.SortFunc(list, func(a, b unionVariantFact) int { return cmp.Compare(a.index, b.index) })
		members := make([]string, len(list))
		for i, item := range list {
			members[i] = item.member
		}
		pf.unions[uName] = members
	}
	return pf, nil
}

func factPayloadLength(fields []string) (int, bool, error) {
	switch fields[0] {
	case "constfn":
		if len(fields) >= 3 {
			n, err := strconv.Atoi(fields[2])
			return n, true, err
		}
	case "constmap":
		if len(fields) >= 3 {
			n, err := strconv.Atoi(fields[2])
			return n, true, err
		}
	case "default", "jsonkey":
		if len(fields) >= 4 {
			n, err := strconv.Atoi(fields[3])
			return n, true, err
		}
	}
	return 0, false, nil
}

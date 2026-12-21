// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package list

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/scanner"
	"go/token"
	"internal/logosfile"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/cache"
	"cmd/go/internal/cfg"
	"cmd/go/internal/fsys"
	"cmd/go/internal/load"
	"cmd/go/internal/logos/config"
	"cmd/go/internal/logos/settings"
	"cmd/internal/logos/editmap"
	"cmd/internal/robustio"
)

var (
	logosStage          string
	logosImplicitExport bool
)

type logosLoweredFile struct {
	File         string          `json:",omitempty"`
	LogosLowered string          `json:",omitempty"`
	LogosEditMap json.RawMessage `json:",omitempty"`
}

func init() {
	if cfg.Logos {
		CmdList.Flag.BoolVar(&settings.CommandLine.JSON, "json-diagnostics", false, "")
	}
}

func logosArmCompiled() {
	// Listing lowers LoGOs sources for export data, but verification
	// stays off: code logos build accepts must list even when logos
	// eject would refuse it as fork-only (SPEC T-0.3).
	if !cfg.Logos || !*listCompiled {
		return
	}
	logosImplicitExport = !*listExport && !*listFind && (cfg.Goos == "android" || cfg.Goos == "ios")
	if logosImplicitExport {
		*listExport = true
	}
	dir, err := os.MkdirTemp("", "logoslist")
	if err != nil {
		base.Fatalf("logos list: creating lowering directory: %v", err)
	}
	logosStage = dir
	base.AtExit(func() {
		load.DisarmLogosEject()
		os.RemoveAll(dir)
	})
	load.ArmLogosEject(dir, false)
}

func logosListPackage(p *load.Package) any {
	if logosImplicitExport {
		p.Export, p.BuildID = "", ""
	}
	if logosStage == "" || p.Standard {
		return &p.PackagePublic
	}
	out := &logosPackage{PackagePublic: &p.PackagePublic}
	var err error
	out.LogosFiles, err = logosFiles(p, logosStage)
	if err != nil {
		if !*listE {
			base.Fatalf("logos list: %v", err)
		}
		p.Error = &load.PackageError{Err: err}
		p.Incomplete = true
		p.CompiledGoFiles = nil
	}
	if !p.DepOnly && (!listJson || listJsonFields.needAny("LogosHints")) {
		out.LogosHints = logosHints(p, logosStage)
	}
	if p.Error != nil {
		for line := range strings.SplitSeq(p.Error.Err.Error(), "\n") {
			if strings.HasPrefix(line, "{") {
				out.LogosDiags = append(out.LogosDiags, json.RawMessage(line))
			}
		}
	}
	return out
}

type logosPackage struct {
	*load.PackagePublic

	LogosFiles []logosLoweredFile `json:",omitempty"`
	LogosHints json.RawMessage    `json:",omitempty"`
	LogosDiags []json.RawMessage  `json:",omitempty"`
}

func logosFillCompiled(pkgs []*load.Package) {
	if logosStage == "" || !cfg.Logos || !*listCompiled {
		return
	}
	exportsOf = make(map[string]string, len(pkgs))
	for _, q := range pkgs {
		exportsOf[q.ImportPath] = q.Export
	}
	overlayReplaces = nil
	if data, err := os.ReadFile(fsys.OverlayFile); err == nil {
		var ov struct {
			Replace map[string]string `json:"Replace"`
		}
		if json.Unmarshal(data, &ov) == nil {
			overlayReplaces = ov.Replace
		}
	}
}

var exportsOf map[string]string

var overlayReplaces map[string]string

func logosFiles(p *load.Package, stage string) ([]logosLoweredFile, error) {
	importPath, _, _ := strings.Cut(p.ImportPath, " [")
	dir := filepath.Join(stage, filepath.FromSlash(importPath))
	names := p.GoFiles
	publish := p.Internal.LogosEject && *listExport && !*listFind && !p.Incomplete && p.Error == nil
	if publish {
		names = p.CompiledGoFiles
	}
	var out []logosLoweredFile
	for i, name := range names {
		if !logosfile.Is(name) {
			continue
		}
		baseName := logosEjectedName(filepath.Base(name))
		lowered := filepath.Join(dir, baseName)
		text, err := os.ReadFile(lowered)
		if err != nil {
			if publish {
				return nil, fmt.Errorf("reading lowered %s: %w", name, err)
			}
			continue
		}
		if publish {
			rebased := logosRebaseLineDirectives(text, p.Dir, name)
			path, err := logosPersistLowered(p.ImportPath, baseName, p.Dir, rebased)
			if err != nil {
				return nil, fmt.Errorf("persisting lowered %s: %w", name, err)
			}
			p.CompiledGoFiles[i] = path
		}
		if listJson && !listJsonFields.needAny("LogosFiles") {
			continue
		}
		raw, err := os.ReadFile(lowered + editmap.Suffix)
		if err == nil {
			out = append(out, logosLoweredFile{File: name, LogosLowered: string(text), LogosEditMap: json.RawMessage(raw)})
		}
	}
	return out, nil
}

func logosPersistLowered(pkg, name, dir string, text []byte) (string, error) {
	cacheDir, _, err := cache.DefaultDir()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "%s/%s\x00%s\x00%s\x00", cfg.Goos, cfg.Goarch, pkg, dir)
	h.Write(text)
	hashDir := filepath.Join(cacheDir, "logos-lowered", fmt.Sprintf("%x", h.Sum(nil)))
	out := filepath.Join(hashDir, name)
	if err := os.MkdirAll(hashDir, 0o777); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(hashDir, ".tmp-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(text)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := robustio.Rename(tmp.Name(), out); err != nil {
		return "", err
	}
	return out, nil
}

func logosRebaseLineDirectives(text []byte, dir, name string) []byte {
	source := name
	if !filepath.IsAbs(source) {
		source = filepath.Join(dir, source)
	}
	source = filepath.Clean(source)
	prefix := "//line " + filepath.Base(source) + ":"
	replacement := "//line " + source + ":"
	fs := token.NewFileSet()
	file := fs.AddFile("", -1, len(text))
	var sc scanner.Scanner
	sc.Init(file, text, nil, scanner.ScanComments)
	var buf bytes.Buffer
	last := 0
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		if tok != token.COMMENT {
			continue
		}
		off := file.Offset(pos)
		if off != 0 && text[off-1] != '\n' {
			continue
		}
		rest, ok := strings.CutPrefix(lit, prefix)
		if !ok {
			continue
		}
		line, col, ok := strings.Cut(rest, ":")
		if !ok || line == "" || col == "" {
			continue
		}
		if _, err := strconv.Atoi(line); err != nil || line[0] < '0' || line[0] > '9' {
			continue
		}
		if _, err := strconv.Atoi(col); err != nil || col[0] < '0' || col[0] > '9' {
			continue
		}
		buf.Write(text[last:off])
		buf.WriteString(replacement)
		last = off + len(prefix)
	}
	if buf.Len() == 0 {
		return text
	}
	buf.Write(text[last:])
	return buf.Bytes()
}

func logosEjectedName(name string) string {
	return strings.TrimSuffix(name, filepath.Ext(name)) + ".go"
}

func logosHints(p *load.Package, stage string) json.RawMessage {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	work, err := os.MkdirTemp(stage, "hints")
	if err != nil {
		return nil
	}
	importcfg := filepath.Join(work, "importcfg")
	if err := os.WriteFile(importcfg, logosImportCfg(p), 0o666); err != nil {
		return nil
	}
	sources, ok := logosHintSources(p)
	if !ok || len(sources) == 0 {
		return nil
	}
	out := filepath.Join(work, "hints.json")
	args := []string{"tool", "compile", "-p", p.ImportPath, "-importcfg", importcfg,
		"-logos.mode=hints", "-logos.hintsout=" + out, "-o", filepath.Join(work, "x.a")}
	cmd := exec.Command(exe, append(args, sources...)...)
	cmd.Args[0] = "logos"
	cmd.Dir = p.Dir
	cmd.Env = cfg.SelfEnv(logosHintsEnv(p))
	if err := cmd.Run(); err != nil {
		return nil
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil
	}
	return json.RawMessage(data)
}

func logosImportCfg(p *load.Package) []byte {
	var buf []byte
	for _, imp := range p.Imports {
		if e := exportsOf[imp]; e != "" {
			buf = append(buf, fmt.Sprintf("packagefile %s=%s\n", imp, e)...)
		}
	}
	return buf
}

func logosHintSources(p *load.Package) ([]string, bool) {
	files := make([]string, 0, len(p.GoFiles))
	for _, name := range p.GoFiles {
		path := filepath.Join(p.Dir, name)
		if back, ok := overlayReplaces[path]; ok {
			path = back
		}
		if _, err := os.Stat(path); err != nil {
			return nil, false
		}
		files = append(files, path)
	}
	return files, true
}

func logosHintsEnv(p *load.Package) []string {
	overrides := map[string]string{
		"GOEXPERIMENT": cfg.Getenv("GOEXPERIMENT"),
		"CGO_ENABLED":  cfg.Getenv("CGO_ENABLED"),
	}
	amd64, arm64 := config.ArchLevels(logosTargetCPU(p))
	if v := cfg.Getenv("GOAMD64"); v != "" {
		amd64 = v
	}
	if v := cfg.Getenv("GOARM64"); v != "" {
		arm64 = v
	}
	if os.Getenv("GOAMD64") == "" {
		overrides["GOAMD64"] = amd64
	}
	if os.Getenv("GOARM64") == "" {
		overrides["GOARM64"] = arm64
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, drop := overrides[k]; drop {
			continue
		}
		env = append(env, kv)
	}
	for _, k := range slices.Sorted(maps.Keys(overrides)) {
		env = append(env, k+"="+overrides[k])
	}
	return env
}

func logosTargetCPU(p *load.Package) string {
	if p.Module == nil || p.Module.Dir == "" {
		return ""
	}
	m := settings.ModuleAt(p.Module.Dir)
	if m.Err != nil || m.File == nil {
		return ""
	}
	return m.File.Build.TargetCPU
}

func logosListNeedsBuildAction(p *load.Package) bool {
	if p.Standard && (p.ImportPath == "builtin" || p.ImportPath == "unsafe") {
		return false
	}
	return len(p.GoFiles)+len(p.CgoFiles) > 0
}

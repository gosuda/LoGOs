// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"internal/logosfile"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"

	"cmd/go/internal/cfg"
	"cmd/go/internal/str"
)

type compiledPkg struct {
	Dir        string
	ImportPath string
	Standard   bool
	DepOnly    bool
	GoFiles    []string
	LogosFiles []compiledFile
	LogosHints json.RawMessage
	LogosDiags []json.RawMessage
	Error      *packageListError
}

type packageListError struct {
	Err string
}

type compiledFile struct {
	File         string
	LogosLowered string
	LogosEditMap json.RawMessage
}

type listRun struct {
	key   string
	pkgs  []compiledPkg
	diags map[string][]Diagnostic
	hints map[string]json.RawMessage
}

type toolchain struct {
	exe string

	mu         sync.Mutex
	last       *listRun
	generation uint64
}

func newToolchain(exe string) *toolchain {
	return &toolchain{exe: exe}
}

func (t *toolchain) DiskChanged() {
	t.mu.Lock()
	t.last = nil
	t.generation++
	t.mu.Unlock()
}

type overlay struct {
	json string
	back map[string]string
}

func newOverlay(buffers map[string][]byte) (*overlay, error) {
	root, err := os.MkdirTemp("", "logoslsp")
	if err != nil {
		return nil, err
	}
	ov := &overlay{json: filepath.Join(root, "overlay.json"), back: make(map[string]string, len(buffers))}
	replace := make(map[string]string, len(buffers))
	for i, path := range slices.Sorted(maps.Keys(buffers)) {
		dir := filepath.Join(root, strconv.Itoa(i))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, errors.Join(err, os.RemoveAll(root))
		}
		backing := filepath.Join(dir, filepath.Base(path))
		if err := os.WriteFile(backing, buffers[path], 0o600); err != nil {
			return nil, errors.Join(err, os.RemoveAll(root))
		}
		cpath := canonicalPath(path)
		replace[cpath] = backing
		replace[lowerDrivePath(cpath)] = backing
		ov.back[backing] = cpath
	}
	data, err := json.Marshal(map[string]map[string]string{"Replace": replace})
	if err != nil {
		return nil, errors.Join(err, os.RemoveAll(root))
	}
	if err := os.WriteFile(ov.json, data, 0o600); err != nil {
		return nil, errors.Join(err, os.RemoveAll(root))
	}
	return ov, nil
}

func (ov *overlay) release() error {
	return os.RemoveAll(filepath.Dir(ov.json))
}

func (ov *overlay) source(file string) string {
	if path, ok := ov.back[file]; ok {
		return path
	}
	return canonicalPath(file)
}

func (t *toolchain) run(ctx context.Context, dir string, args ...string) (stdout, stderr []byte, err error) {
	cmd := exec.CommandContext(ctx, t.exe, args...)
	cmd.Args[0] = "logos"
	cmd.Dir = dir
	cmd.Env = cfg.SelfEnv(cmd.Environ())
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err = cmd.Run()
	return so.Bytes(), se.Bytes(), err
}

func runKey(dir string, buffers map[string][]byte) string {
	h := sha256.New()
	h.Write([]byte(dir))
	h.Write([]byte{0})
	for _, path := range slices.Sorted(maps.Keys(buffers)) {
		h.Write([]byte(path))
		h.Write([]byte{0})
		h.Write(fmt.Appendf(nil, "%d:", len(buffers[path])))
		h.Write(buffers[path])
	}
	return string(h.Sum(nil))
}

func canonicalBuffers(buffers map[string][]byte) map[string][]byte {
	for path := range buffers {
		if canonicalPath(path) != path {
			out := make(map[string][]byte, len(buffers))
			for _, path := range slices.Sorted(maps.Keys(buffers)) {
				out[canonicalPath(path)] = buffers[path]
			}
			return out
		}
	}
	return buffers
}

func (t *toolchain) runOnce(ctx context.Context, dir string, buffers map[string][]byte) (*listRun, error) {
	dir = canonicalPath(dir)
	buffers = canonicalBuffers(buffers)
	key := runKey(dir, buffers)
	t.mu.Lock()
	last := t.last
	generation := t.generation
	t.mu.Unlock()
	if last != nil && last.key == key {
		return last, nil
	}
	ov, err := newOverlay(buffers)
	if err != nil {
		return nil, err
	}
	pkgs, stderr, err := t.list(ctx, dir, ov)
	if cleanupErr := ov.release(); cleanupErr != nil {
		return nil, errors.Join(err, cleanupErr)
	}
	if err != nil {
		return nil, err
	}
	last = &listRun{
		key:   key,
		pkgs:  pkgs,
		diags: parseCompiledDiags(stderr, ov, pkgs),
		hints: make(map[string]json.RawMessage, len(pkgs)),
	}
	for _, p := range pkgs {
		if len(p.LogosHints) > 0 {
			last.hints[p.Dir] = p.LogosHints
		}
	}
	t.mu.Lock()
	if t.generation == generation {
		t.last = last
	}
	t.mu.Unlock()
	return last, nil
}

func (t *toolchain) list(ctx context.Context, dir string, ov *overlay) ([]compiledPkg, []byte, error) {
	stdout, stderr, err := t.run(ctx, dir, "list", "-e", "-deps", "-export", "-compiled", "-buildvcs=false", "-json", "--json-diagnostics", "-overlay="+ov.json, ".")
	if err != nil {
		return nil, nil, fmt.Errorf("logos list: %w: %s", err, bytes.TrimSpace(stderr[:min(len(stderr), 1024)]))
	}
	root := canonicalPath(dir)
	var pkgs []compiledPkg
	var foundRoot bool
	var count int
	dec := json.NewDecoder(bytes.NewReader(stdout))
	for {
		var p compiledPkg
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, nil, fmt.Errorf("decoding logos list -compiled output: %w", err)
		}
		count++
		if p.Dir == "" {
			if p.DepOnly && p.ImportPath != "" && p.Error != nil && p.Error.Err != "" {
				continue
			}
			return nil, nil, fmt.Errorf("decoding logos list -compiled output: package %d has no Dir", count)
		}
		p.Dir = canonicalPath(p.Dir)
		if sameDir(p.Dir, root) {
			foundRoot = true
		}
		pkgs = append(pkgs, p)
	}
	if !foundRoot {
		return nil, nil, fmt.Errorf("logos list printed no package for %s: %s", root, bytes.TrimSpace(stderr[:min(len(stderr), 1024)]))
	}
	return pkgs, stderr, nil
}

func sameDir(a, b string) bool {
	a = canonicalPath(a)
	b = canonicalPath(b)
	return str.HasFilePathPrefix(a, b) && str.HasFilePathPrefix(b, a)
}

func parseCompiledDiags(stderr []byte, ov *overlay, pkgs []compiledPkg) map[string][]Diagnostic {
	diags := make(map[string][]Diagnostic)
	add := func(line []byte) {
		d, ok := parseDiagnostic(line)
		if !ok {
			return
		}
		remapped := ov.source(d.File)
		if remapped != d.File {
			d.File = remapped
			d.Raw = remapRawFile(d.Raw, d.File)
		}
		dir := filepath.Dir(d.File)
		if d.RuleID == "" && hasDiagnostic(diags[dir], d) {
			return
		}
		diags[dir] = append(diags[dir], d)
	}
	for line := range bytes.SplitSeq(stderr, []byte("\n")) {
		add(line)
	}
	for _, p := range pkgs {
		for _, line := range p.LogosDiags {
			add(line)
		}
	}
	return diags
}

func hasDiagnostic(out []Diagnostic, d Diagnostic) bool {
	if d.RuleID != "" {
		return false
	}
	return slices.ContainsFunc(out, func(e Diagnostic) bool {
		return e.RuleID == "" && e.File == d.File && e.Span == d.Span && e.Severity == d.Severity && e.Message == d.Message
	})
}

func (t *toolchain) Lower(ctx context.Context, dir string, buffers map[string][]byte) (*Lowering, error) {
	buffers = canonicalBuffers(buffers)
	last, err := t.runOnce(ctx, dir, buffers)
	if err != nil {
		return nil, err
	}
	low := &Lowering{}
	for _, p := range last.pkgs {
		if p.Standard {
			continue
		}
		low.Dirs = append(low.Dirs, filepath.Clean(p.Dir))
		names := make(map[string]compiledFile, len(p.LogosFiles))
		for _, f := range p.LogosFiles {
			names[f.File] = f
		}
		for _, name := range p.GoFiles {
			if !logosfile.Is(name) {
				continue
			}
			path := filepath.Join(p.Dir, name)
			f, ok := names[name]
			if !ok {
				low.Missing = append(low.Missing, path)
				continue
			}
			file, err := compiledLoweredFile(path, f, buffers)
			if err != nil {
				low.Missing = append(low.Missing, path)
				continue
			}
			low.Files = append(low.Files, file)
		}
	}
	return low, nil
}

func compiledLoweredFile(path string, f compiledFile, buffers map[string][]byte) (LoweredFile, error) {
	var file LoweredFile
	var err error
	file.Out = []byte(f.LogosLowered)
	if err := json.Unmarshal(f.LogosEditMap, &file.Map); err != nil {
		return LoweredFile{}, err
	}
	file.Src, err = sourceText(path, buffers)
	if err != nil {
		return LoweredFile{}, err
	}
	file.Path = path
	return file, nil
}

func sourceText(path string, buffers map[string][]byte) ([]byte, error) {
	if data, ok := buffers[path]; ok {
		return data, nil
	}
	return os.ReadFile(path)
}

func (t *toolchain) Diagnose(ctx context.Context, dir string, buffers map[string][]byte) ([]Diagnostic, error) {
	last, err := t.runOnce(ctx, dir, buffers)
	if err != nil {
		return nil, err
	}
	return last.diags[canonicalPath(dir)], nil
}

func (t *toolchain) Hints(ctx context.Context, dir string, buffers map[string][]byte) (json.RawMessage, error) {
	last, err := t.runOnce(ctx, dir, buffers)
	if err != nil {
		return nil, err
	}
	return last.hints[canonicalPath(dir)], nil
}

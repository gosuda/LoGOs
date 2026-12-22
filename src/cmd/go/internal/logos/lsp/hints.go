// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"cmd/go/internal/logos/hints"
)

type HintsFunc func(method string, params, hints json.RawMessage) (json.RawMessage, error)

type HintsJSONFunc func(ctx context.Context, dir string, buffers map[string][]byte) (json.RawMessage, error)

type CodeActionsFunc func(diags [][]byte, src []byte, rng json.RawMessage) ([]hints.CodeAction, error)

func includeCopiedTryOperands(raw json.RawMessage, dir string, back map[string]string, fresh map[string]*lowered) json.RawMessage {
	report, err := hints.Decode(raw)
	if err != nil {
		return raw
	}
	changed := false
	for _, file := range report.Files {
		path := filepath.Clean(file.File)
		if source, ok := back[path]; ok {
			path = source
		} else if !filepath.IsAbs(path) {
			if report.Package != "" && filepath.Dir(path) == filepath.FromSlash(report.Package) {
				path = filepath.Base(path)
			}
			path = filepath.Join(dir, path)
		}
		if filepath.Dir(path) != dir {
			continue
		}
		lw := fresh[path]
		if lw == nil || len(file.Sites) == 0 {
			continue
		}
		pm := lw.pm
		starts := make(map[int]int)
		for _, segment := range pm.Segments {
			if segment.Orig >= 0 {
				starts[segment.Orig+segment.Len] = segment.Orig
			}
		}
		for i := range file.Sites {
			site := &file.Sites[i]
			if site.Kind != hints.SiteTry {
				continue
			}
			end, ok := pm.orig.checkedOffset(Position(site.Range.Start))
			if !ok || end >= len(pm.orig.data) || pm.orig.data[end] != '?' {
				continue
			}
			if start, ok := starts[end]; ok {
				site.Range.Start = hints.Position(pm.orig.position(start))
				changed = true
			}
		}
	}
	if !changed {
		return raw
	}
	data, err := json.Marshal(report)
	if err != nil {
		return raw
	}
	return data
}

func servesHints(method string) bool {
	return method == "textDocument/inlayHint" || method == "textDocument/hover"
}

func (p *Proxy) spawnHints(ctx context.Context, id json.RawMessage, pend pending, result any) bool {
	p.stopMu.Lock()
	defer p.stopMu.Unlock()
	if p.stopped {
		return false
	}
	select {
	case p.hintSem <- struct{}{}:
	default:
		return false
	}
	p.tasks.Go(func() {
		defer func() { <-p.hintSem }()
		p.respond(id, p.mergeHints(ctx, pend, result))
		p.finish(id)
	})
	return true
}

func (p *Proxy) mergeHints(ctx context.Context, pend pending, result any) any {
	hints, st, err := p.packageHints(ctx, pend.path)
	if err != nil {
		p.logf("hints for %s: %v", pend.path, err)
		return result
	}
	if _, ok := p.opts.Compiler.(*toolchain); ok && (!pend.fixHas || pend.fixVersion != st.gen || pend.lw != nil && p.tables.Load().bySrc[pend.path] != pend.lw) {
		return result
	}
	raw, err := p.opts.Hints(pend.method, pend.params, hints)
	if err != nil {
		p.logf("hints for %s: %v", pend.path, err)
		return result
	}
	extra, err := decode(raw)
	if err != nil {
		p.logf("hints for %s: %v", pend.path, err)
		return result
	}
	if !p.hintsFresh(st) {
		return result
	}
	if pend.method == "textDocument/inlayHint" {
		return appendList(result, extra)
	}
	return mergeHover(result, extra)
}

func (p *Proxy) packageHints(ctx context.Context, path string) (json.RawMessage, hintsSnapshot, error) {
	if p.opts.HintsJSON == nil {
		return nil, hintsSnapshot{}, errors.New("no hints runner")
	}
	st := p.hintsState(path)
	if st.unit == nil {
		return nil, st, fmt.Errorf("no open package for %s", path)
	}
	if st.hit {
		return st.hints, st, nil
	}
	hints, err := p.opts.HintsJSON(ctx, st.unit.dir, st.buffers)
	if err != nil {
		return nil, st, err
	}
	p.storeHints(st, hints)
	return hints, st, nil
}

type hintsSnapshot struct {
	unit     *unit
	gen      int
	hit      bool
	hints    json.RawMessage
	buffers  map[string][]byte
	versions map[string]int
}

func (p *Proxy) hintsState(path string) hintsSnapshot {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	u := p.st.unitFor(path)
	if u == nil {
		return hintsSnapshot{}
	}
	if _, ok := p.opts.Compiler.(*toolchain); ok {
		if u.dirty || !u.hintsOK {
			return hintsSnapshot{}
		}
		return hintsSnapshot{unit: u, gen: u.gen, hit: true, hints: u.hints}
	}
	consumer := u
	if u.hintsOK {
		consumer = nil
	}
	buffers, versions := p.overlayLocked(consumer)
	if u.hintsOK {
		return hintsSnapshot{unit: u, gen: u.gen, hit: true, hints: u.hints, buffers: buffers, versions: versions}
	}
	return hintsSnapshot{unit: u, gen: u.gen, buffers: buffers, versions: versions}
}

func (p *Proxy) hintsFresh(st hintsSnapshot) bool {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hintsFreshLocked(st)
}

func (p *Proxy) hintsFreshLocked(st hintsSnapshot) bool {
	if st.unit == nil || p.st.units[st.unit.dir] != st.unit || st.unit.gen != st.gen {
		return false
	}
	if st.hit && st.versions == nil {
		return true
	}
	remaining := 0
	for path := range st.versions {
		if !inModCache(path) {
			remaining++
		}
	}
	p.compilerDocsLocked(func(path string, t *text, version int) bool {
		if inModCache(path) {
			return true
		}
		v, ok := st.versions[path]
		if !ok || v != version || !bytes.Equal(st.buffers[path], t.data) {
			remaining = -1
			return false
		}
		remaining--
		return true
	})
	return remaining == 0
}

func (p *Proxy) storeHints(st hintsSnapshot, hints json.RawMessage) {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.hintsFreshLocked(st) {
		return
	}
	st.unit.hints, st.unit.hintsOK = hints, true
}

func appendList(base, extra any) any {
	b, _ := base.([]any)
	e, _ := extra.([]any)
	if b == nil && e == nil {
		return base
	}
	return append(b, e...)
}

func mergeHover(base, extra any) any {
	b, _ := base.(map[string]any)
	e, _ := extra.(map[string]any)
	if b == nil {
		return extra
	}
	if e == nil {
		return base
	}
	bc, _ := b["contents"].(map[string]any)
	ec, _ := e["contents"].(map[string]any)
	bk, _ := bc["kind"].(string)
	ek, _ := ec["kind"].(string)
	bv, ok1 := bc["value"].(string)
	ev, ok2 := ec["value"].(string)
	if bk == "" || bk != ek || !ok1 || !ok2 {
		return base
	}
	sep := "\n\n---\n\n"
	if bk == "plaintext" {
		sep = "\n\n"
	}
	bc["value"] = bv + sep + ev
	if b["range"] == nil && e["range"] != nil {
		b["range"] = e["range"]
	}
	return base
}

func (p *Proxy) mergeCodeActions(pend pending, result any) any {
	if p.opts.CodeActions == nil {
		return result
	}
	st := p.autofixObserve(pend.path)
	if pend.fixHas && (!st.open || st.version != pend.fixVersion) {
		return []any{}
	}
	if !st.current || len(st.lines) == 0 {
		return result
	}
	var req struct {
		Range json.RawMessage `json:"range"`
	}
	if err := json.Unmarshal(pend.params, &req); err != nil {
		return result
	}
	actions, err := p.opts.CodeActions(st.lines, st.src, req.Range)
	if err != nil {
		p.logf("code actions for %s: %v", pend.path, err)
		return result
	}
	if len(actions) == 0 {
		return result
	}
	base, _ := result.([]any)
	base = slices.Grow(base, len(actions))
	for i := range actions {
		base = append(base, &actions[i])
	}
	return base
}

func (p *Proxy) docVersion(path string) (int, bool) {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	doc := p.st.docs[path]
	if doc == nil {
		return 0, false
	}
	return doc.version, true
}

type autofixState struct {
	lines   [][]byte
	src     []byte
	version int
	open    bool
	current bool
}

func (p *Proxy) autofixObserve(path string) autofixState {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	doc, u := p.st.docs[path], p.st.unitFor(path)
	if doc == nil {
		return autofixState{}
	}
	st := autofixState{version: doc.version, open: true}
	if u == nil {
		return st
	}
	if version, ok := u.diagVersions[path]; !ok || version != doc.version {
		return st
	}
	for _, d := range u.diags {
		if d.File == path {
			st.lines = append(st.lines, d.Raw)
		}
	}
	st.src, st.current = doc.text.data, true
	return st
}

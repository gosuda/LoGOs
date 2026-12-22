// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

type document struct {
	uri       string
	version   int
	text      *text
	publisher string
}

type unit struct {
	dir   string
	dirs  map[string]bool
	paths map[string]bool
	diags []Diagnostic
	dirty bool
	retry bool

	diagVersions map[string]int

	gen    int
	lowGen int

	hints   json.RawMessage
	hintsOK bool
}

type store struct {
	mu               sync.Mutex
	docs             map[string]*document
	oversized        map[string]*document
	units            map[string]*unit
	flights          map[string]chan struct{}
	lastPublishedGen int
}

func (s *store) init() {
	s.docs = make(map[string]*document)
	s.oversized = make(map[string]*document)
	s.units = make(map[string]*unit)
	s.flights = make(map[string]chan struct{})
}

func (s *store) open(path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.docs[path] != nil || s.oversized[path] != nil
}

func (s *store) setDoc(uri, path string, version int, t *text) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putLocked(path, &document{uri: uri, version: version, text: t})
}

func (s *store) putLocked(path string, doc *document) {
	if doc.text == nil {
		s.oversized[path] = doc
		if s.docs[path] != nil {
			delete(s.docs, path)
			s.touchLocked(path)
			s.dropUnitLocked(filepath.Dir(path))
		}
		return
	}
	delete(s.oversized, path)
	doc.publisher = ""
	s.docs[path] = doc
	s.touchLocked(path)
}

func (s *store) change(path string, version int, changes []contentChange) bool {
	_, _, ok := s.changeText(path, version, changes)
	return ok
}

func (s *store) changeText(path string, version int, changes []contentChange) (*text, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc := s.docs[path]
	if doc == nil {
		doc = s.oversized[path]
	}
	if doc == nil || version <= doc.version {
		return nil, false, false
	}
	next, ok, bare := applyChangesBareCR(doc.text, changes)
	if !ok {
		return nil, false, false
	}
	if next == nil && !isGoPath(path) {
		return nil, false, false
	}
	doc.text, doc.version = next, version
	s.putLocked(path, doc)
	return next, bare, true
}

func (s *store) forget(path string) bool {
	s.mu.Lock()
	doc := s.docs[path]
	delete(s.oversized, path)
	if doc == nil {
		s.mu.Unlock()
		return false
	}
	text := doc.text
	s.mu.Unlock()

	saved := isLogosPath(path) && diskEqual(path, text.data)

	s.mu.Lock()
	defer s.mu.Unlock()
	if cur := s.docs[path]; cur != doc || cur.text != text {
		if cur == nil {
			return false
		}
		delete(s.docs, path)
		s.touchLocked(path)
		s.dropUnitLocked(filepath.Dir(path))
		return isLogosPath(path)
	}
	delete(s.docs, path)
	dir := filepath.Dir(path)
	if saved {
		for _, u := range s.units {
			if u.dir == dir || u.dirs[dir] {
				u.gen++
				s.lastPublishedGen = max(s.lastPublishedGen, u.gen)
				if u.dirty {
					u.hints, u.hintsOK = nil, false
					u.diags, u.diagVersions = nil, nil
				} else {
					delete(u.diagVersions, path)
				}
			}
		}
		s.dropUnitLocked(dir)
		return false
	}
	s.touchLocked(path)
	s.dropUnitLocked(dir)
	return isLogosPath(path)
}

func diskEqual(path string, data []byte) bool {
	disk, err := os.ReadFile(path)
	return err == nil && bytes.Equal(disk, data)
}

func (s *store) touchLocked(path string) {
	dir := filepath.Dir(path)
	if s.units[dir] == nil {
		s.units[dir] = &unit{dir: dir}
	}
	for _, u := range s.units {
		if u.dir == dir || u.dirs[dir] {
			u.dirty = true
			u.gen++
			u.hints, u.hintsOK = nil, false
			u.diags, u.diagVersions = nil, nil
		}
	}
}

func (s *store) dropUnitLocked(dir string) {
	for path := range s.docs {
		if filepath.Dir(path) == dir {
			return
		}
	}
	delete(s.units, dir)
}

func (s *store) unitFor(path string) *unit {
	return s.units[filepath.Dir(path)]
}

func (s *store) currentPublisherLocked(doc *document, path string) *unit {
	u := s.units[doc.publisher]
	if u == nil || u.dirty || u.retry || !u.paths[path] {
		return nil
	}
	return u
}

func (p *Proxy) currentFilePublisherLocked(path string) *unit {
	lw := p.files[path]
	if lw == nil || !lw.fresh {
		return nil
	}
	u := p.st.units[lw.publisher]
	if u == nil {
		u = p.st.unitFor(path)
	}
	if u == nil || lw.gen != u.lowGen || u.dirty || u.retry || !u.paths[path] {
		return nil
	}
	return u
}

func (p *Proxy) rehomeLocked() {
	var dirs []string
	for path, lw := range p.files {
		if !lw.fresh || p.st.units[lw.publisher] != nil {
			continue
		}
		if dirs == nil {
			dirs = slices.Sorted(maps.Keys(p.st.units))
		}
		for _, dir := range dirs {
			u := p.st.units[dir]
			if u.dirty || u.retry || u.lowGen == 0 || !u.paths[path] {
				continue
			}
			if doc := p.st.docs[path]; doc != nil && doc.publisher == lw.publisher {
				doc.publisher = dir
			}
			next := *lw
			next.publisher, next.gen = dir, u.lowGen
			p.files[path] = &next
			break
		}
	}
}

func (s *store) unitNeed() map[string]bool {
	need := make(map[string]bool)
	for _, u := range s.units {
		maps.Copy(need, u.paths)
	}
	return need
}

func (p *Proxy) ensure(ctx context.Context) {
	for first := true; ctx.Err() == nil; first = false {
		select {
		case <-p.done:
			return
		default:
		}
		p.st.mu.Lock()
		if first {
			p.st.admitRetriesLocked()
		}
		var dir string
		for _, d := range slices.Sorted(maps.Keys(p.st.units)) {
			if p.st.units[d].dirty || p.st.flights[d] != nil {
				dir = d
				break
			}
		}
		if dir == "" {
			p.st.mu.Unlock()
			return
		}
		if done := p.st.flights[dir]; done != nil {
			p.st.mu.Unlock()
			select {
			case <-done:
			case <-ctx.Done():
				return
			case <-p.done:
				return
			}
			continue
		}
		done := make(chan struct{})
		p.st.flights[dir] = done
		u := p.st.units[dir]
		u.dirty, u.retry = false, false
		u.lowGen = 0
		u.hints, u.hintsOK = nil, false
		u.diags, u.diagVersions = nil, nil
		buffers := make(map[string][]byte, len(p.st.docs))
		versions := make(map[string]int, len(p.st.docs))
		for path, doc := range p.st.docs {
			buffers[path] = doc.text.data
			versions[path] = doc.version
		}
		p.st.mu.Unlock()

		result, err := p.compile(ctx, dir, buffers)
		if p.apply(u, result, versions) {
			p.recordLowering(dir, err)
			p.syncGopls()
			p.publishAll()
		}

		p.st.mu.Lock()
		delete(p.st.flights, dir)
		close(done)
		p.st.mu.Unlock()
	}
}

func (s *store) admitRetriesLocked() {
	for dir, u := range s.units {
		if u.retry && s.flights[dir] == nil {
			u.dirty = true
		}
	}
}

func (p *Proxy) recordLowering(dir string, lerr error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if lerr != nil {
		if len(p.lowerErr) >= maxLowerErrs {
			clear(p.lowerErr)
		}
		p.lowerErr[dir] = lerr
	} else {
		delete(p.lowerErr, dir)
	}
}

type compileResult struct {
	low     *Lowering
	back    map[string]string
	diags   []Diagnostic
	hints   json.RawMessage
	hintsOK bool
}

func (p *Proxy) compile(ctx context.Context, dir string, buffers map[string][]byte) (compileResult, error) {
	if tc, ok := p.opts.Compiler.(*toolchain); ok {
		run, err := tc.load(ctx, dir, buffers)
		if err != nil {
			p.logf("lowering %s: %v", dir, err)
			return compileResult{}, err
		}
		dir = filepath.Clean(dir)
		return compileResult{low: run.lowering(buffers), back: run.back, diags: run.diags[dir], hints: run.hints[dir], hintsOK: true}, nil
	}
	low, err := p.opts.Compiler.Lower(ctx, dir, buffers)
	if err != nil {
		p.logf("lowering %s: %v", dir, err)
		return compileResult{}, err
	}
	diags, err := p.opts.Compiler.Diagnose(ctx, dir, buffers)
	if err != nil {
		p.logf("diagnosing %s: %v", dir, err)
	}
	return compileResult{low: low, diags: diags}, nil
}

func (p *Proxy) apply(u *unit, result compileResult, versions map[string]int) bool {
	low := result.low
	fresh := make(map[string]*lowered)
	if low != nil {
		for _, f := range low.Files {
			virt := virtualPath(f.Path)
			if _, err := os.Lstat(virt); !os.IsNotExist(err) {
				continue
			}
			pm, err := newPosMap(f.Src, f.Out, f.Map)
			if err != nil {
				p.logf("%v", err)
				fresh[f.Path] = nil
				continue
			}
			fresh[f.Path] = &lowered{src: f.Path, virt: virt, pm: pm}
		}
	}
	if len(result.hints) != 0 {
		result.hints = includeCopiedTryOperands(result.hints, u.dir, result.back, fresh)
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	if p.st.units[u.dir] != u || u.dirty {
		return false
	}
	u.retry = low == nil
	if low == nil {
		low = &Lowering{Dirs: slices.Collect(maps.Keys(u.dirs)), Missing: slices.Collect(maps.Keys(u.paths))}
	}
	u.dirs = make(map[string]bool, len(low.Dirs))
	for _, d := range low.Dirs {
		u.dirs[d] = true
	}
	u.diags = result.diags
	u.diagVersions = versions
	u.hints, u.hintsOK = result.hints, result.hintsOK
	p.st.lastPublishedGen = max(p.st.lastPublishedGen, u.gen) + 1
	u.gen = p.st.lastPublishedGen
	u.lowGen = u.gen
	previous := u.paths
	u.paths = make(map[string]bool, len(low.Files)+len(low.Missing))
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, f := range low.Files {
		lw, ok := fresh[f.Path]
		doc := p.st.docs[f.Path]
		owner := p.st.unitFor(f.Path)
		if doc != nil && owner != u {
			version, captured := versions[f.Path]
			if !captured || version != doc.version || !bytes.Equal(doc.text.data, f.Src) || p.st.currentPublisherLocked(doc, f.Path) == owner {
				u.paths[f.Path] = true
				continue
			}
		} else if doc == nil && owner != nil && owner != u && p.currentFilePublisherLocked(f.Path) == owner {
			u.paths[f.Path] = true
			continue
		}
		if !ok || lw != nil && (p.st.docs[lw.virt] != nil || p.st.oversized[lw.virt] != nil) {
			delete(p.files, f.Path)
			continue
		}
		u.paths[f.Path] = true
		if lw == nil {
			p.staleFromLocked(u, f.Path)
			continue
		}
		lw.fresh = doc == nil || owner != u || bytes.Equal(doc.text.data, f.Src)
		if doc != nil {
			if lw.fresh {
				doc.publisher = u.dir
			} else {
				doc.publisher = ""
			}
		}
		lw.gen = u.gen
		lw.publisher = u.dir
		p.files[f.Path] = lw
	}
	for _, path := range low.Missing {
		u.paths[path] = true
		p.staleFromLocked(u, path)
	}
	need := p.st.unitNeed()
	for path := range need {
		if (u.retry || previous[path]) && !u.paths[path] && p.st.unitFor(path) == u {
			p.staleFromLocked(u, path)
		}
	}
	p.pruneLocked(need)
	return true
}

type snapshotCountsResult struct {
	Dirs      map[string]int `json:"dirs"`
	DiagCache int            `json:"diagCache"`
}

func (p *Proxy) snapshotCounts(ctx context.Context, m *message) {
	p.ensure(ctx)
	p.respond(m.ID, p.countSnapshots())
}

func (p *Proxy) countSnapshots() snapshotCountsResult {
	p.work.Lock()
	defer p.work.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	gens := make(map[string]map[int]struct{})
	for path, lw := range p.files {
		dir := filepath.Dir(path)
		set := gens[dir]
		if set == nil {
			set = make(map[int]struct{})
			gens[dir] = set
		}
		set[lw.gen] = struct{}{}
	}
	out := make(map[string]int, len(gens))
	for dir, set := range gens {
		out[dir] = len(set)
	}
	return snapshotCountsResult{Dirs: out, DiagCache: len(p.srvDiags)}
}

func (p *Proxy) staleFromLocked(u *unit, path string) {
	if doc := p.st.docs[path]; doc != nil {
		if publisher := p.st.currentPublisherLocked(doc, path); publisher != nil && publisher != u {
			return
		}
		doc.publisher = ""
	} else if publisher := p.currentFilePublisherLocked(path); publisher != nil && publisher != u {
		return
	}
	p.staleLocked(path)
}

func (p *Proxy) staleLocked(path string) {
	if lw := p.files[path]; lw != nil && lw.fresh {
		stale := *lw
		stale.fresh = false
		p.files[path] = &stale
	}
}

func (p *Proxy) pruneLocked(need map[string]bool) {
	maps.DeleteFunc(p.files, func(path string, _ *lowered) bool { return !need[path] })
	tb := &tables{bySrc: make(map[string]*lowered, len(p.files)), byVirt: make(map[string]*lowered, len(p.files))}
	for path, lw := range p.files {
		tb.bySrc[path] = lw
		tb.byVirt[lw.virt] = lw
	}
	p.tables.Store(tb)
}

func (p *Proxy) syncGopls() {
	for _, m := range p.virtualMessages() {
		p.send(p.server, m)
	}
}

func (p *Proxy) virtualMessages() []*message {
	p.st.mu.Lock()
	p.mu.Lock()
	defer p.st.mu.Unlock()
	defer p.mu.Unlock()
	var msgs []*message
	want := make(map[string]bool, len(p.files))
	for _, path := range slices.Sorted(maps.Keys(p.files)) {
		lw := p.files[path]
		want[lw.virt] = true
		msgs = append(msgs, p.openOrChangeLocked(lw)...)
	}
	for _, virt := range slices.Sorted(maps.Keys(p.virt)) {
		if !want[virt] {
			msgs = append(msgs, p.notification("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: pathURI(virt)}})...)
			delete(p.virt, virt)
			delete(p.srvDiags, pathURI(virt))
		}
	}
	return msgs
}

func (p *Proxy) openOrChangeLocked(lw *lowered) []*message {
	out := lw.pm.low.data
	vd := p.virt[lw.virt]
	if vd == nil {
		p.virt[lw.virt] = &virtDoc{lw: lw, version: 1}
		return p.notification("textDocument/didOpen", didOpenParams{
			TextDocument: textDocumentItem{URI: lw.virtURI(), LanguageID: "go", Version: 1, Text: string(out)},
		})
	}
	same := bytes.Equal(vd.lw.pm.low.data, out)
	vd.lw = lw
	if same {
		return nil
	}
	vd.version++
	return p.notification("textDocument/didChange", didChangeParams{
		TextDocument:   versionedID{URI: lw.virtURI(), Version: vd.version},
		ContentChanges: []contentChange{{Text: string(out)}},
	})
}

func (p *Proxy) notification(method string, params any) []*message {
	raw, err := json.Marshal(params)
	if err != nil {
		p.logf("encoding %s: %v", method, err)
		return nil
	}
	return []*message{{Method: method, Params: raw}}
}

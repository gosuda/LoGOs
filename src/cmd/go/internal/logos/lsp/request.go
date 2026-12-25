// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"context"
	"encoding/json"
	"path/filepath"
)

var nullResult = json.RawMessage("null")

const (
	codeRequestFailed    = -32803
	codeRequestCancelled = -32800
)

func (p *Proxy) clientRequest(ctx context.Context, m *message) {
	switch m.Method {
	case "initialize":
		p.initialize(m)
	case "shutdown":
		p.mu.Lock()
		p.shutdown = true
		clear(p.pending)
		clear(p.lowerErr)
		p.mu.Unlock()
		p.addPending(m.ID, pending{method: "shutdown"})
		p.send(p.server, m)
	case "logos/snapshotCounts":
		p.snapshotCounts(ctx, m)
	default:
		p.request(ctx, m)
	}
}

func (p *Proxy) initialize(m *message) {
	if params, err := decode(m.Params); err == nil {
		p.rememberRoots(params)
		p.plaintextHover = prefersPlaintextHover(params)
		dropPositionEncodings(params)
		if raw, err := encode(params); err == nil {
			m.Params = raw
		}
	}
	p.addPending(m.ID, pending{method: m.Method})
	p.send(p.server, m)
}

func prefersPlaintextHover(params any) bool {
	root, _ := params.(map[string]any)
	caps, _ := root["capabilities"].(map[string]any)
	doc, _ := caps["textDocument"].(map[string]any)
	hover, _ := doc["hover"].(map[string]any)
	formats, _ := hover["contentFormat"].([]any)
	for _, format := range formats {
		switch format {
		case "plaintext":
			return true
		case "markdown":
			return false
		}
	}
	return false
}

func dropPositionEncodings(params any) {
	root, _ := params.(map[string]any)
	caps, _ := root["capabilities"].(map[string]any)
	general, _ := caps["general"].(map[string]any)
	delete(general, "positionEncodings")
}

func dropDiagnosticProvider(result any) {
	root, _ := result.(map[string]any)
	caps, _ := root["capabilities"].(map[string]any)
	delete(caps, "diagnosticProvider")
}

func requestPath(params any) string {
	root, _ := params.(map[string]any)
	td, _ := root["textDocument"].(map[string]any)
	uri, _ := td["uri"].(string)
	path, err := uriPath(uri)
	if err != nil {
		return ""
	}
	return path
}

func (p *Proxy) target(path string) (*lowered, bool) {
	if !isLogosPath(path) {
		return nil, true
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	// An importer can map a definition into an open document, but only
	// the document's current owner can serve requests originating there.
	if doc := p.st.docs[path]; doc != nil {
		owner := p.st.unitFor(path)
		if owner == nil || p.st.currentPublisherLocked(doc, path) != owner {
			return nil, false
		}
	}
	lw := p.tables.Load().bySrc[path]
	return lw, lw != nil && lw.fresh
}

func (p *Proxy) localHintParams(m *message, params any) (json.RawMessage, error) {
	obj, ok := params.(map[string]any)
	if !ok || m.Method != "textDocument/hover" || p.opts.Hints == nil {
		return m.Params, nil
	}
	const key = "logosPlaintextHover"
	if _, supplied := obj[key]; !supplied && !p.plaintextHover {
		return m.Params, nil
	}
	obj[key] = p.plaintextHover
	defer delete(obj, key)
	return encode(obj)
}

func (p *Proxy) request(ctx context.Context, m *message) {
	params, err := decode(m.Params)
	if err != nil {
		p.send(p.server, m)
		return
	}
	path := requestPath(params)
	switch m.Method {
	case "textDocument/formatting", "textDocument/rangeFormatting":
		if isLogosPath(path) {
			p.formatLogos(ctx, m, params, path)
			return
		}
	case "textDocument/onTypeFormatting":
		if isLogosPath(path) {
			p.declineFormatting(m)
			return
		}
	}
	p.activateOutside(path)
	p.ensure(ctx)
	p.work.Lock()
	defer p.work.Unlock()
	lw, ok := p.target(path)
	if !ok {
		p.absent(m, path)
		return
	}
	tb := p.tables.Load()
	localParams, err := p.localHintParams(m, params)
	if err != nil {
		p.fail(m.ID, codeRequestFailed, err.Error())
		return
	}
	pend := pending{method: m.Method, path: path, lw: lw, tb: tb, params: localParams}
	out := &message{ID: m.ID, Method: m.Method, Params: m.Params}
	if params != nil {
		if out.Params, err = encode(tb.toLowered().rewrite(params, lw)); err != nil {
			p.send(p.client, &message{ID: m.ID, Result: nullResult})
			return
		}
	}
	switch m.Method {
	case "textDocument/codeAction", "textDocument/rename":
		pend.edits = p.editSnapshot(tb)
	default:
		if _, compilerHints := p.opts.Compiler.(*toolchain); compilerHints && servesHints(m.Method) && p.opts.Hints != nil {
			snapshot := p.hintsState(path)
			pend.fixVersion, pend.fixHas = snapshot.gen, snapshot.hit
		}
	}
	if !p.track(m.ID, pend) {
		p.fail(m.ID, codeRequestFailed, "too many pending requests")
		return
	}
	p.send(p.server, out)
}

func (p *Proxy) editSnapshot(tb *tables) map[string]editRevision {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	revs := make(map[string]editRevision, len(p.st.docs)+len(p.st.oversized))
	for _, docs := range []map[string]*document{p.st.docs, p.st.oversized} {
		for path, doc := range docs {
			rev := editRevision{doc: doc, version: doc.version}
			rev.virtual = p.virtualVersionLocked(tb.bySrc[path])
			revs[path] = rev
		}
	}
	for path, mirror := range p.st.outside {
		revs[path] = editRevision{mirror: mirror}
	}
	for path, entry := range p.untrackedGo {
		if _, ok := revs[path]; !ok {
			revs[path] = editRevision{untracked: entry}
		}
	}
	return revs
}

func (p *Proxy) virtualVersionLocked(lw *lowered) int {
	if lw == nil {
		return 0
	}
	if vd := p.virt[lw.virt]; vd != nil && vd.lw == lw {
		return vd.version
	}
	return 0
}

func (p *Proxy) currentSourceLocked(pend pending, path string, version any) bool {
	doc := p.st.docs[path]
	if doc == nil {
		doc = p.st.oversized[path]
	}
	rev := pend.edits[path]
	if doc != rev.doc || doc != nil && doc.version != rev.version || p.st.outside[path] != rev.mirror {
		return false
	}
	if lw := pend.tb.bySrc[path]; lw != nil && !lw.fresh {
		return false
	}
	p.mu.Lock()
	entry := p.untrackedGo[path]
	p.mu.Unlock()
	if rev.untracked != nil {
		if doc != nil || entry != rev.untracked {
			return false
		}
		if version == nil {
			return true
		}
		v, ok := number(version)
		return ok && v == entry.version
	}
	if entry != nil && doc == nil {
		return false
	}
	if version == nil || doc == nil {
		return true
	}
	v, ok := number(version)
	return ok && v == rev.version
}

func (p *Proxy) validEditLocked(pend pending, edit map[string]any) bool {
	target := func(uri string, version any) bool {
		path, err := uriPath(uri)
		return err == nil && p.currentSourceLocked(pend, path, version)
	}
	changes, _ := edit["changes"].(map[string]any)
	for uri := range changes {
		if !target(uri, nil) {
			return false
		}
	}
	entries, _ := edit["documentChanges"].([]any)
	for _, entry := range entries {
		op, _ := entry.(map[string]any)
		if td, ok := op["textDocument"].(map[string]any); ok {
			uri, _ := td["uri"].(string)
			if !target(uri, td["version"]) {
				return false
			}
			continue
		}
		for _, key := range []string{"uri", "oldUri", "newUri"} {
			if uri, ok := op[key].(string); ok && !target(uri, nil) {
				return false
			}
		}
	}
	return true
}

func (p *Proxy) currentEdits(pend pending, result any) any {
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	current := p.currentSourceLocked(pend, pend.path, nil)
	if pend.method == "textDocument/rename" {
		edit, _ := result.(map[string]any)
		if !current || !p.validEditLocked(pend, edit) {
			return nil
		}
		return result
	}
	if !current {
		return []any{}
	}
	actions, ok := result.([]any)
	if !ok {
		return result
	}
	kept := actions[:0]
	for _, action := range actions {
		obj, _ := action.(map[string]any)
		if edit, ok := obj["edit"].(map[string]any); ok && !p.validEditLocked(pend, edit) {
			continue
		}
		kept = append(kept, action)
	}
	return kept
}

func (p *Proxy) absent(m *message, path string) {
	if m.Method == "textDocument/codeAction" && isLogosPath(path) {
		p.respond(m.ID, p.finishResult(pending{method: m.Method, path: path, params: m.Params}, []any{}))
		return
	}
	if isLogosPath(path) && p.lowerFailed(path) {
		p.fail(m.ID, codeRequestFailed, "lowering failed")
		return
	}
	p.send(p.client, &message{ID: m.ID, Result: nullResult})
}

func (p *Proxy) lowerFailed(path string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lowerErr[filepath.Dir(path)] != nil
}

func (p *Proxy) track(id json.RawMessage, pend pending) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.pending) >= maxPending {
		return false
	}
	p.pending[string(id)] = pend
	return true
}

func (p *Proxy) declineFormatting(m *message) {
	reason := m.Method + " is not supported for LoGOs sources: gopls would format the lowered Go text, not the source"
	p.fail(m.ID, codeRequestFailed, reason)
}

func (p *Proxy) fromServer(ctx context.Context, m *message) {
	switch {
	case m.isResponse():
		p.serverResponse(ctx, m)
	case !m.isRequest() && m.Method == "textDocument/publishDiagnostics":
		p.serverDiagnostics(m)
	default:
		p.forwardToClient(m)
	}
}

func (p *Proxy) forwardToClient(m *message) {
	if params, err := decode(m.Params); err == nil && params != nil {
		if raw, err := encode(p.tables.Load().toSource().rewrite(params, nil)); err == nil {
			m.Params = raw
		}
	}
	p.send(p.client, m)
}

func (p *Proxy) serverResponse(ctx context.Context, m *message) {
	p.mu.Lock()
	pend, ok := p.pending[string(m.ID)]
	p.mu.Unlock()
	if !ok && len(m.Error) == 0 {
		p.fail(m.ID, codeRequestCancelled, "request canceled")
		p.finish(m.ID)
		return
	}
	result, err := decode(m.Result)
	if len(m.Error) > 0 || err != nil {
		p.send(p.client, m)
		p.finish(m.ID)
		return
	}
	w := pend.tb.toSource()
	w.edits = pend.edits
	result = p.finishResult(pend, w.rewrite(prepareResult(pend, result), pend.lw))
	if pend.edits != nil {
		result = p.currentEdits(pend, result)
		p.mu.Lock()
		_, active := p.pending[string(m.ID)]
		p.mu.Unlock()
		if !active {
			p.fail(m.ID, codeRequestCancelled, "request canceled")
			return
		}
	}
	if p.opts.Hints != nil && servesHints(pend.method) && p.spawnHints(ctx, m.ID, pend, result) {
		return
	}
	p.respond(m.ID, result)
	p.finish(m.ID)
}

func (p *Proxy) finishResult(pend pending, result any) any {
	switch pend.method {
	case "initialize":
		dropDiagnosticProvider(result)
	case "textDocument/codeAction":
		return p.mergeCodeActions(pend, result)
	}
	return result
}

func (p *Proxy) respond(id json.RawMessage, result any) {
	raw, err := encode(result)
	if err != nil {
		p.logf("encoding a response: %v", err)
		raw = nullResult
	}
	p.send(p.client, &message{ID: id, Result: raw})
}

func (p *Proxy) serverDiagnostics(m *message) {
	params, err := decode(m.Params)
	root, _ := params.(map[string]any)
	uri, _ := root["uri"].(string)
	if err != nil || uri == "" {
		p.send(p.client, m)
		return
	}
	list, _ := root["diagnostics"].([]any)
	version, hasVer := number(root["version"])
	path := p.docPath(uri)
	p.pub.Lock()
	defer p.pub.Unlock()

	p.st.mu.Lock()
	p.mu.Lock()
	tb := p.tables.Load()
	lw := tb.byVirt[path]
	if virtPath, err := uriPath(uri); err == nil && virtPath != "" {
		lw = tb.byVirt[virtPath]
		if lw != nil {
			path = virtPath
		}
	}
	doc := p.st.docs[path]
	if doc == nil {
		doc = p.st.oversized[path]
	}
	// Bind unversioned reports to the revision at receipt. Closed files
	// have no local revision; their reports apply only while closed.
	live := lw != nil || doc != nil
	current := 0
	if lw != nil {
		vd := p.virt[path]
		if vd == nil || vd.lw != lw {
			p.mu.Unlock()
			p.st.mu.Unlock()
			return
		}
		current = vd.version
		uri = lw.virtURI()
	} else if doc != nil {
		current = doc.version
		uri = doc.uri
	}
	if live && hasVer && version != current {
		p.mu.Unlock()
		p.st.mu.Unlock()
		return
	}
	if len(list) == 0 {
		delete(p.srvDiags, uri)
	} else {
		items, _ := json.Marshal(list)
		p.srvDiags[uri] = serverDiags{version: current, hasVer: live, raw: items}
	}
	over := len(p.srvDiags) > maxDiagURIs
	p.mu.Unlock()
	p.st.mu.Unlock()
	if lw != nil {
		uri = lw.srcURI()
	}
	p.publishLocked(uri)
	if over {
		p.evictDiags()
	}
}

func (p *Proxy) evictDiags() {
	p.st.mu.Lock()
	p.mu.Lock()
	tb := p.tables.Load()
	var cleared []string
	for uri := range p.srvDiags {
		if len(p.srvDiags) <= maxDiagURIs {
			break
		}
		path, _ := uriPath(uri)
		if p.st.docs[path] != nil || p.st.oversized[path] != nil || tb.byVirt[path] != nil {
			continue
		}
		delete(p.srvDiags, uri)
		if _, sent := p.sent[uri]; sent {
			cleared = append(cleared, uri)
		}
	}
	p.mu.Unlock()
	p.st.mu.Unlock()
	for _, uri := range cleared {
		p.publishLocked(uri)
	}
}

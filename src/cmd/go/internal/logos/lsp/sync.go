// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type textDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int    `json:"version"`
	Text       string `json:"text"`
}

type didOpenParams struct {
	TextDocument textDocumentItem `json:"textDocument"`
}

type contentChange struct {
	Range *Range `json:"range,omitempty"`
	Text  string `json:"text"`
}

type docIdentifier struct {
	URI string `json:"uri"`
}

type versionedID struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
}

type didChangeParams struct {
	TextDocument   versionedID     `json:"textDocument"`
	ContentChanges []contentChange `json:"contentChanges"`
}

type docParams struct {
	TextDocument docIdentifier `json:"textDocument"`
}

type watchedParams struct {
	Changes []struct {
		URI string `json:"uri"`
	} `json:"changes"`
}

func (p *Proxy) fromClient(ctx context.Context, m *message) {
	switch {
	case m.isResponse():
		p.send(p.server, m)
	case m.isRequest():
		p.clientRequest(ctx, m)
	default:
		p.clientNotification(ctx, m)
	}
}

func (p *Proxy) clientNotification(ctx context.Context, m *message) {
	switch m.Method {
	case "textDocument/didOpen":
		p.didOpen(m)
	case "textDocument/didChange":
		p.didChange(m)
	case "textDocument/didSave":
		p.didSave(ctx, m)
	case "textDocument/didClose":
		p.didClose(ctx, m)
	case "workspace/didChangeWatchedFiles":
		p.watched(m)
	case "workspace/didChangeWorkspaceFolders":
		p.changeWorkspaceFolders(m.Params)
		p.send(p.server, m)
	case "$/cancelRequest":
		p.cancelPending(m)
		p.send(p.server, m)
	default:
		p.send(p.server, m)
	}
}

func (p *Proxy) cancelPending(m *message) {
	v, err := decode(m.Params)
	root, _ := v.(map[string]any)
	if err != nil || root == nil {
		return
	}
	raw, err := encode(root["id"])
	if err != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.pending, string(raw))
}

func trackedPath(path string) bool { return isLogosPath(path) || isGoPath(path) }

func (p *Proxy) docPath(uri string) string {
	path, err := uriPath(uri)
	if err != nil || !trackedPath(path) {
		return ""
	}
	if p.st.open(path) {
		return path
	}
	return p.contain(path)
}

func (p *Proxy) contain(path string) string {
	p.rootsMu.RLock()
	defer p.rootsMu.RUnlock()
	if len(p.roots) == 0 {
		return path
	}
	for _, root := range p.roots {
		prefix := root
		if !strings.HasSuffix(prefix, string(os.PathSeparator)) {
			prefix += string(os.PathSeparator)
		}
		if path == root || strings.HasPrefix(path, prefix) {
			return path
		}
	}
	return ""
}

func (p *Proxy) rememberRoots(params any) {
	root, _ := params.(map[string]any)
	var uris []string
	if uri, _ := root["rootUri"].(string); uri != "" {
		uris = append(uris, uri)
	}
	folders, _ := root["workspaceFolders"].([]any)
	for _, f := range folders {
		if m, _ := f.(map[string]any); m != nil {
			if uri, _ := m["uri"].(string); uri != "" {
				uris = append(uris, uri)
			}
		}
	}
	var roots []string
	for _, uri := range uris {
		if path, err := uriPath(uri); err == nil && path != "" {
			roots = append(roots, path)
		}
	}
	p.rootsMu.Lock()
	p.roots = roots
	p.rootsMu.Unlock()
}

func (p *Proxy) changeWorkspaceFolders(raw json.RawMessage) {
	type folder struct {
		URI string `json:"uri"`
	}
	var params struct {
		Event struct {
			Added   []folder `json:"added"`
			Removed []folder `json:"removed"`
		} `json:"event"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		p.logf("didChangeWorkspaceFolders: %v", err)
		return
	}
	p.rootsMu.Lock()
	defer p.rootsMu.Unlock()
	for _, f := range params.Event.Removed {
		if path, err := uriPath(f.URI); err == nil && path != "" {
			p.roots = slices.DeleteFunc(p.roots, func(root string) bool { return root == path })
		}
	}
	for _, f := range params.Event.Added {
		if path, err := uriPath(f.URI); err == nil && path != "" && !slices.Contains(p.roots, path) {
			p.roots = append(p.roots, path)
		}
	}
}

// untrackedDocument classifies a URI without admitting it to the workspace.
// File aliases share a version; other schemes keep their own URI identity.
func untrackedDocument(uri string) (goKey string, forward bool) {
	if len(uri) >= 5 && strings.EqualFold(uri[:5], "file:") {
		path, err := uriPath(uri)
		if err != nil || isLogosPath(path) {
			return "", false
		}
		if isGoPath(path) {
			return path, true
		}
		return "", true
	}
	// Opaque URIs such as untitled:foo.lgo have no URL.Path.
	name, _, _ := strings.Cut(uri, "?")
	name, _, _ = strings.Cut(name, "#")
	name, err := url.PathUnescape(name)
	if err != nil || isLogosPath(name) {
		return "", false
	}
	if isGoPath(name) {
		return uri, true
	}
	return "", true
}

func (p *Proxy) forwardDocument(m *message, path, uri string, version int) {
	if path != "" {
		if !isLogosPath(path) {
			p.send(p.server, m)
		}
		return
	}
	key, forward := untrackedDocument(uri)
	if !forward {
		return
	}
	if key != "" {
		switch m.Method {
		case "textDocument/didOpen":
			p.untrackedMu.Lock()
			p.untrackedSeq++
			p.untrackedGo[key] = untrackedDoc{version: version, gen: p.untrackedSeq}
			p.untrackedMu.Unlock()
		case "textDocument/didChange":
			p.untrackedMu.Lock()
			entry, open := p.untrackedGo[key]
			if !open || version <= entry.version {
				p.untrackedMu.Unlock()
				return
			}
			entry.version = version
			p.untrackedGo[key] = entry
			p.untrackedMu.Unlock()
		case "textDocument/didClose":
			p.untrackedMu.Lock()
			delete(p.untrackedGo, key)
			p.untrackedMu.Unlock()
		}
	}
	p.send(p.server, m)
}

func (p *Proxy) forgetUntracked(key string) {
	p.untrackedMu.Lock()
	delete(p.untrackedGo, key)
	p.untrackedMu.Unlock()
}

func (p *Proxy) untrackedEntry(key string) (untrackedDoc, bool) {
	p.untrackedMu.Lock()
	defer p.untrackedMu.Unlock()
	entry, ok := p.untrackedGo[key]
	return entry, ok
}

func (p *Proxy) didOpen(m *message) {
	var params didOpenParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didOpen: %v", err)
		return
	}
	item := params.TextDocument
	path := p.docPath(item.URI)
	p.forgetUntracked(path)
	if path != "" {
		if len(item.Text) > maxDocBytes {
			p.logf("didOpen: ignoring oversized document %s", path)
			if isGoPath(path) {
				p.st.setDoc(item.URI, path, item.Version, nil)
			}
		} else {
			p.st.setDoc(item.URI, path, item.Version, newText([]byte(item.Text)))
		}
	}
	if isGoPath(path) {
		p.releaseVirtual(path)
	}
	p.forwardDocument(m, path, item.URI, item.Version)
}

func (p *Proxy) releaseVirtual(path string) {
	p.st.mu.Lock()
	p.mu.Lock()
	lw := p.tables.Load().byVirt[path]
	if lw != nil {
		delete(p.files, lw.src)
		p.pruneLocked(p.st.unitNeed())
	}
	p.mu.Unlock()
	p.st.mu.Unlock()
	if lw != nil {
		p.syncGopls()
	}
}

func (p *Proxy) didChange(m *message) {
	var params didChangeParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didChange: %v", err)
		return
	}
	path := p.docPath(params.TextDocument.URI)
	// Adding a workspace folder does not supply the missing open text.
	if _, outside := p.untrackedEntry(path); outside {
		path = ""
	}
	if path != "" {
		next, bare, ok := p.st.changeText(path, params.TextDocument.Version, params.ContentChanges)
		if !ok {
			p.logf("didChange: ignoring change for %s version %d", path, params.TextDocument.Version)
			return
		}
		if bare && next != nil && isGoPath(path) {
			if raw, err := encode(didChangeParams{TextDocument: versionedID{URI: params.TextDocument.URI, Version: params.TextDocument.Version}, ContentChanges: []contentChange{{Text: string(next.data)}}}); err == nil {
				p.send(p.server, &message{Method: m.Method, Params: raw})
				return
			}
		}
	}
	p.forwardDocument(m, path, params.TextDocument.URI, params.TextDocument.Version)
}

func containsBareCR(data []byte) bool {
	for len(data) > 0 {
		i := bytes.IndexByte(data, '\r')
		if i < 0 {
			return false
		}
		if i+1 == len(data) || data[i+1] != '\n' {
			return true
		}
		data = data[i+2:]
	}
	return false
}

func containsBareCRString(s string) bool {
	for len(s) > 0 {
		i := strings.IndexByte(s, '\r')
		if i < 0 {
			return false
		}
		if i+1 == len(s) || s[i+1] != '\n' {
			return true
		}
		s = s[i+2:]
	}
	return false
}

func applyChanges(t *text, changes []contentChange) (*text, bool) {
	next, ok, _ := applyChangesBareCR(t, changes)
	return next, ok
}

func applyChangesBareCR(t *text, changes []contentChange) (*text, bool, bool) {
	b := newBatch(t)
	bare := false
	hadRanged := false
	docBare := false
	docBareKnown := false
	fullText := ""
	hasFullText := false
	for _, c := range changes {
		if c.Range == nil {
			b.setFull(c.Text)
			fullText = c.Text
			hasFullText = true
			docBare, docBareKnown = false, false
			continue
		}
		r := c.Range
		if r.Start.Line < 0 || r.Start.Character < 0 ||
			r.End.Line < 0 || r.End.Character < 0 ||
			r.Start.Line > r.End.Line ||
			(r.Start.Line == r.End.Line && r.Start.Character > r.End.Character) {
			return nil, false, false
		}
		if !b.has {
			continue
		}
		start, startOK := b.checkedOffset(r.Start)
		end, endOK := b.checkedOffset(r.End)
		if !startOK || !endOK {
			return nil, false, false
		}
		hadRanged = true
		if !docBareKnown {
			if hasFullText {
				docBare = containsBareCRString(fullText)
			} else if t != nil {
				docBare = containsBareCR(t.data)
			}
			docBareKnown = true
		}
		if docBare {
			bare = true
		}
		b.replaceRange(start, end, c.Text)
		hasFullText = false
		if containsBareCRString(c.Text) {
			docBare, docBareKnown = true, true
		}
	}
	if !b.has || b.total > maxDocBytes {
		return nil, true, bare
	}
	data := b.materialize()
	if hadRanged && containsBareCR(data) {
		bare = true
	}
	return newText(data), true, bare
}

func (p *Proxy) didSave(ctx context.Context, m *message) {
	var params docParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didSave: %v", err)
		return
	}
	path := p.docPath(params.TextDocument.URI)
	if p.st.open(path) {
		p.ensure(ctx)
	}
	p.forwardDocument(m, path, params.TextDocument.URI, 0)
}

func (p *Proxy) didClose(ctx context.Context, m *message) {
	var params docParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didClose: %v", err)
		return
	}
	path := p.docPath(params.TextDocument.URI)
	p.forgetUntracked(path)
	unsaved := p.st.forget(path)
	p.mu.Lock()
	delete(p.srvDiags, params.TextDocument.URI)
	p.mu.Unlock()
	p.forwardDocument(m, path, params.TextDocument.URI, 0)
	if unsaved {
		p.ensure(ctx)
	}
	p.st.mu.Lock()
	need := p.st.unitNeed()
	p.st.mu.Unlock()
	p.work.Lock()
	defer p.work.Unlock()
	p.mu.Lock()
	p.pruneLocked(need)
	p.mu.Unlock()
	p.syncGopls()
	p.publishAll()
}

func (p *Proxy) watched(m *message) {
	var params watchedParams
	if err := json.Unmarshal(m.Params, &params); err == nil {
		p.markIfRelevant(params)
	}
	p.send(p.server, m)
}

func (p *Proxy) markIfRelevant(params watchedParams) {
	relevant := false
	for _, c := range params.Changes {
		path, err := uriPath(c.URI)
		if err == nil && (trackedPath(path) || isModuleFile(path)) {
			relevant = true
		}
	}
	if !relevant {
		return
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	for _, u := range p.st.units {
		u.dirty = true
		u.gen++
	}
	if len(p.st.units) > 0 {
		p.opts.Compiler.DiskChanged()
	}
}

func isModuleFile(path string) bool {
	switch filepath.Base(path) {
	case "go.mod", "go.sum", "go.work", "go.work.sum", "logos.toml":
		return true
	}
	return false
}

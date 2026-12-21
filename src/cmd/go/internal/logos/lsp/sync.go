// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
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
// Local module documents (go.mod/go.work) also forward outside roots.
func (p *Proxy) untrackedDocument(uri string) (goKey string, forward bool) {
	if len(uri) >= 5 && strings.EqualFold(uri[:5], "file:") {
		path, err := uriPath(uri)
		if err != nil || isLogosPath(path) {
			return "", false
		}
		if isGoPath(path) {
			return path, true
		}
		switch filepath.Base(path) {
		case "go.mod", "go.work":
			return "", true
		}
		if p.contain(path) == "" {
			return "", false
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

func (p *Proxy) reserveUntrackedGo(path string, version int, t *text) {
	if path == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.untrackedGo == nil {
		p.untrackedGo = make(map[string]*untrackedGoDoc)
	}
	p.untrackedGo[path] = &untrackedGoDoc{version: version, text: t}
}

func (p *Proxy) deleteUntrackedGo(path string) {
	if path == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.untrackedGo, path)
}

func (p *Proxy) hasUntrackedGo(path string) bool {
	if path == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.untrackedGo[path]
	return ok
}

// untrackedReservedLocked reports whether path is reserved by an
// outside-root user Go buffer. The caller must hold p.mu.
func (p *Proxy) untrackedReservedLocked(path string) bool {
	_, ok := p.untrackedGo[path]
	return ok
}

// releaseUntrackedGoOnClose removes an outside-root Go reservation and
// marks any still-open Logos sibling unit dirty, letting a subsequent
// request restore the virtual URI. The caller captures key/reserved
// before forwarding (forwardDocument may itself delete an untracked
// reservation) and calls this after forwarding, so the forwarded
// didClose precedes any virtual didOpen restored by a subsequent
// request. It locks st.mu before p.mu, matching apply/releaseVirtual.
// No virtual open is sent here.
func (p *Proxy) releaseUntrackedGoOnClose(key string, reserved bool) {
	if !reserved || key == "" {
		return
	}
	p.st.mu.Lock()
	p.mu.Lock()
	delete(p.untrackedGo, key)
	p.st.reviveVirtualLocked(key)
	p.mu.Unlock()
	p.st.mu.Unlock()
}

func (p *Proxy) forwardDocument(m *message, path, uri string, version int) {
	if path != "" {
		if !isLogosPath(path) {
			p.send(p.server, m)
		}
		return
	}
	key, forward := p.untrackedDocument(uri)
	if !forward {
		return
	}
	invalidate := ""
	if key != "" {
		switch m.Method {
		case "textDocument/didOpen":
			p.mu.Lock()
			if p.untrackedGo == nil {
				p.untrackedGo = make(map[string]*untrackedGoDoc)
			}
			if _, ok := p.untrackedGo[key]; !ok {
				p.untrackedGo[key] = &untrackedGoDoc{version: version}
			}
			p.mu.Unlock()
		case "textDocument/didChange":
			var params didChangeParams
			if err := json.Unmarshal(m.Params, &params); err != nil {
				return
			}
			p.mu.Lock()
			doc, open := p.untrackedGo[key]
			if !open || doc == nil || version <= doc.version {
				p.mu.Unlock()
				return
			}
			updated, ok := applyChanges(doc.text, params.ContentChanges)
			if !ok {
				p.mu.Unlock()
				return
			}
			doc.text = updated
			doc.version = version
			p.mu.Unlock()
			invalidate = key
		case "textDocument/didClose":
			p.deleteUntrackedGo(key)
		}
	}
	p.send(p.server, m)
	if invalidate != "" {
		p.st.mu.Lock()
		p.st.reviveVirtualLocked(invalidate)
		p.st.mu.Unlock()
	}
}

func (p *Proxy) didOpen(m *message) {
	var params didOpenParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didOpen: %v", err)
		return
	}
	item := params.TextDocument
	// An explicit open supplies the source for lowering even outside the
	// workspace. Other notifications can then find it through st.open.
	path, err := uriPath(item.URI)
	goPath := ""
	if err == nil && isGoPath(path) {
		goPath = path
	}
	if err != nil || !trackedPath(path) {
		path = ""
	} else if isGoPath(path) && !p.st.open(path) {
		path = p.contain(path)
	}
	p.deleteUntrackedGo(path)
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
	if goPath != "" {
		if path == "" {
			// An outside-root Go buffer reserves its normalized URI
			// before a virtual sibling is released here or assigned
			// later in apply, so lowering cannot overwrite it.
			var retained *text
			if len(item.Text) > maxDocBytes {
				p.logf("didOpen: ignoring oversized document %s", goPath)
			} else {
				retained = newText([]byte(item.Text))
			}
			p.reserveUntrackedGo(goPath, item.Version, retained)
			p.st.mu.Lock()
			p.st.reviveVirtualLocked(goPath)
			p.st.mu.Unlock()
		}
		p.releaseVirtual(goPath)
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
	if p.hasUntrackedGo(path) {
		path = ""
	}
	if path != "" && !p.st.change(path, params.TextDocument.Version, params.ContentChanges) {
		p.logf("didChange: ignoring change for %s version %d", path, params.TextDocument.Version)
		return
	}
	p.forwardDocument(m, path, params.TextDocument.URI, params.TextDocument.Version)
}

func applyChanges(t *text, changes []contentChange) (*text, bool) {
	for _, c := range changes {
		if c.Range == nil {
			if len(c.Text) > maxDocBytes {
				t = nil
			} else {
				t = newText([]byte(c.Text))
			}
			continue
		}
		r := c.Range
		if r.Start.Line < 0 || r.Start.Character < 0 ||
			r.End.Line < 0 || r.End.Character < 0 ||
			r.Start.Line > r.End.Line ||
			(r.Start.Line == r.End.Line && r.Start.Character > r.End.Character) {
			return nil, false
		}
		if t == nil {
			continue
		}
		start, startOK := t.checkedOffset(r.Start)
		end, endOK := t.checkedOffset(r.End)
		if !startOK || !endOK {
			return nil, false
		}
		if len(t.data)-(end-start)+len(c.Text) > maxDocBytes {
			t = nil
			continue
		}
		t = t.replace(start, end, c.Text)
	}
	return t, true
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
	goKey, _ := p.untrackedDocument(params.TextDocument.URI)
	goReserved := p.hasUntrackedGo(goKey)
	unsaved := p.st.forget(path)
	p.mu.Lock()
	delete(p.srvDiags, params.TextDocument.URI)
	p.mu.Unlock()
	p.forwardDocument(m, path, params.TextDocument.URI, 0)
	p.releaseUntrackedGoOnClose(goKey, goReserved)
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

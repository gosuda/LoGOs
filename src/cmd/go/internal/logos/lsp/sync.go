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
	Changes []json.RawMessage `json:"changes"`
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
	if p.roots == nil {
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
	if len(uris) != 0 || len(folders) != 0 {
		roots = make([]string, 0, len(uris))
	}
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
	if p.roots == nil && len(params.Event.Added) != 0 {
		p.roots = make([]string, 0, len(params.Event.Added))
	}
	for _, f := range params.Event.Added {
		if path, err := uriPath(f.URI); err == nil && path != "" && !slices.Contains(p.roots, path) {
			p.roots = append(p.roots, path)
		}
	}
}

// untrackedDocument classifies a URI without admitting it to the workspace.
// File aliases share a mirror; other schemes keep their own URI identity.
// A local module document (go.mod/go.work) forwards only when already mirrored, when inside a workspace root, or when no roots are known (p.roots == nil). didOpen mirrors an explicitly identified module document (languageId matching the file name) before forwarding, so a first outside-root open identified that way forwards through the mirror; an unidentified fresh outside-root module document with known local roots does not forward, and a re-open of a closed module mirror outside the roots does not forward again.
func (p *Proxy) untrackedDocument(uri string) (key string, forward bool) {
	if len(uri) >= 5 && strings.EqualFold(uri[:5], "file:") {
		path, err := uriPath(uri)
		if err != nil {
			return "", false
		}
		switch filepath.Base(path) {
		case "go.mod", "go.work":
			p.rootsMu.RLock()
			noRoots := p.roots == nil
			p.rootsMu.RUnlock()
			if p.outside[path] != nil || p.contain(path) != "" || noRoots {
				return path, true
			}
			return "", false
		}
		if !trackedPath(path) && p.outside[path] == nil && p.contain(path) == "" {
			return "", false
		}
		return path, !isLogosPath(path)
	}
	if u, err := url.Parse(uri); err != nil || u.Scheme == "" {
		return "", false
	}
	// Opaque URIs such as untitled:foo.lgo have no URL.Path.
	name, _, _ := strings.Cut(uri, "?")
	name, _, _ = strings.Cut(name, "#")
	name, err := url.PathUnescape(name)
	if err != nil || isLogosPath(name) {
		return "", false
	}
	return uri, true
}

func (p *Proxy) reserveUntrackedGo(path string, version int, t *text) {
	if path == "" {
		return
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.untrackedGo == nil {
		p.untrackedGo = make(map[string]*untrackedGoDoc)
	}
	p.untrackedGo[path] = &untrackedGoDoc{version: version, text: t}
	p.st.reviveVirtualLocked(path)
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
// before forwarding and calls this after forwarding, so the forwarded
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

func (p *Proxy) forwardDocument(m *message, path string, id versionedID, changes []contentChange) {
	if path != "" {
		if !isLogosPath(path) {
			p.send(p.server, m)
		}
		return
	}
	key, forward := p.untrackedDocument(id.URI)
	if key != "" && !p.updateOutside(m.Method, key, id, changes) {
		return
	}
	if forward {
		p.send(p.server, m)
	}
}

func (p *Proxy) updateOutside(method, key string, id versionedID, changes []contentChange) bool {
	doc := p.outside[key]
	switch method {
	case "textDocument/didOpen":
		if doc != nil && doc.uri == "" && p.contain(key) == "" {
			return false
		}
		doc = &document{uri: id.URI}
	case "textDocument/didChange":
		if doc == nil || doc.uri == "" || id.Version <= doc.version {
			return false
		}
	case "textDocument/didClose":
		if doc != nil && doc.uri == "" {
			return false
		}
		if doc != nil && (filepath.Base(key) == "go.mod" || filepath.Base(key) == "go.work") {
			doc.uri, doc.text = "", nil
			return true
		}
		delete(p.outside, key)
		p.st.putOutside(key, nil)
		return doc != nil
	default:
		return doc != nil && doc.uri != ""
	}
	next, ok := applyChanges(doc.text, changes)
	if !ok {
		return false
	}
	doc.text, doc.version = next, id.Version
	p.outside[key] = doc
	if isLogosPath(key) {
		p.st.putOutside(key, doc.text)
		return true
	}
	if isGoPath(key) {
		// Go buffers outside the roots are reserved in the same generation
		// as the mirror edit, so a lowered sibling cannot shadow them.
		p.reserveUntrackedGo(key, id.Version, next)
	}
	return true
}

func (p *Proxy) activateOutside(path string) {
	if len(p.outside) == 0 || !isLogosPath(path) {
		return
	}
	if doc := p.outside[path]; (doc == nil || doc.text == nil) && !p.st.open(path) {
		return
	}
	dir := filepath.Dir(path)
	for name, doc := range p.outside {
		if doc.text != nil && isLogosPath(name) && filepath.Dir(name) == dir {
			p.st.setDoc(doc.uri, name, doc.version, doc.text)
			delete(p.outside, name)
			p.st.dropOutside(name)
		}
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
	// A loose Logos document outside every root and module directory
	// is mirrored instead; a later request activates it.
	path, err := uriPath(item.URI)
	goPath := ""
	modulePath := ""
	if err == nil && isGoPath(path) {
		goPath = path
	}
	if err == nil {
		if base := filepath.Base(path); (base == "go.mod" || base == "go.work") && item.LanguageID == base {
			modulePath = path
		}
	}
	if err != nil || !trackedPath(path) {
		path = ""
	} else if isLogosPath(path) && !p.st.open(path) && p.contain(path) == "" && !dirHasModuleContext(filepath.Dir(path)) {
		path = ""
	} else if isGoPath(path) && !p.st.open(path) {
		path = p.contain(path)
	}
	if path != "" {
		delete(p.outside, path)
		p.st.putOutside(path, nil)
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
		}
		p.releaseVirtual(goPath)
	}
	if modulePath != "" && p.outside[modulePath] == nil {
		// An explicitly identified module document is mirrored on open so
		// untrackedDocument forwards its first outside-root open through
		// the mirror.
		p.outside[modulePath] = &document{uri: item.URI}
	}
	p.forwardDocument(m, path, versionedID{URI: item.URI, Version: item.Version}, []contentChange{{Text: item.Text}})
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
	// Adding a folder does not move an open mirror into the lowering store.
	if _, outside := p.outside[path]; outside || p.hasUntrackedGo(path) {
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
	p.forwardDocument(m, path, params.TextDocument, params.ContentChanges)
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
	p.forwardDocument(m, path, versionedID{URI: params.TextDocument.URI}, nil)
}

func (p *Proxy) didClose(ctx context.Context, m *message) {
	var params docParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didClose: %v", err)
		return
	}
	path := p.docPath(params.TextDocument.URI)
	if path != "" {
		delete(p.outside, path)
		p.st.putOutside(path, nil)
	}
	goKey, _ := p.untrackedDocument(params.TextDocument.URI)
	goReserved := p.hasUntrackedGo(goKey)
	refresh := p.st.forget(path)
	if path != "" {
		p.st.mu.Lock()
		retired := p.st.unitFor(path) == nil
		p.st.mu.Unlock()
		if retired {
			if tc, ok := p.opts.Compiler.(*toolchain); ok {
				tc.retireDir(filepath.Dir(path))
			}
		}
	}
	p.mu.Lock()
	delete(p.srvDiags, params.TextDocument.URI)
	p.mu.Unlock()
	p.forwardDocument(m, path, versionedID{URI: params.TextDocument.URI}, nil)
	p.releaseUntrackedGoOnClose(goKey, goReserved)
	if refresh {
		p.ensure(ctx)
	}
	p.work.Lock()
	defer p.work.Unlock()
	p.st.mu.Lock()
	p.mu.Lock()
	p.rehomeLocked()
	p.pruneLocked(p.st.unitNeed())
	p.mu.Unlock()
	p.st.mu.Unlock()
	p.syncGopls()
	p.publishAll()
}

func (p *Proxy) watched(m *message) {
	var params watchedParams
	if err := json.Unmarshal(m.Params, &params); err != nil {
		p.logf("didChangeWatchedFiles: %v", err)
		return
	}
	kept := params.Changes[:0]
	relevant := false
	for _, raw := range params.Changes {
		var c docIdentifier
		if err := json.Unmarshal(raw, &c); err != nil {
			p.logf("watched file: %v", err)
			continue
		}
		if path, err := uriPath(c.URI); err == nil {
			relevant = relevant || trackedPath(path) || isModuleFile(path)
			if !isLogosPath(path) {
				kept = append(kept, raw)
			}
		} else if _, forward := p.untrackedDocument(c.URI); forward {
			kept = append(kept, raw)
		}
	}
	if relevant {
		p.markDiskChange()
	}
	if len(kept) == 0 {
		return
	}
	if len(kept) != len(params.Changes) {
		params.Changes = kept
		raw, err := json.Marshal(params)
		if err != nil {
			p.logf("watched files: %v", err)
			return
		}
		m.Params = raw
	}
	p.send(p.server, m)
}

func (p *Proxy) markDiskChange() {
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

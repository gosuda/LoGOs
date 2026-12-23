// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestProxyWorkspaceEditSnapshot(t *testing.T) {
	for _, ext := range []string{"go", "lgo"} {
		for _, method := range []string{"textDocument/codeAction", "textDocument/rename"} {
			t.Run(ext+"/"+method, func(t *testing.T) {
				testWorkspaceEditForms(t, ext, method)
			})
		}
	}
}

func testWorkspaceEditForms(t *testing.T, ext, method string) {
	for _, form := range []string{"changes", "documentChanges"} {
		for _, event := range []string{"fresh", "changeB", "reopenA", "reopenB", "changeC", "cancel"} {
			t.Run(form+"/"+event, func(t *testing.T) {
				workspaceEditCase{ext, method, form, event}.check(t)
			})
		}
	}
}

type workspaceEditCase struct{ ext, method, form, event string }

func (c workspaceEditCase) check(t *testing.T) {
	ext, method, event := c.ext, c.method, c.event
	p := newProxy(io.Discard, Options{Compiler: newFakeCompiler(), CodeActions: codeActionsAdapter})
	p.server = &writer{w: io.Discard}
	notify := func(method string, params any) {
		p.fromClient(t.Context(), &message{Method: method, Params: toJSON(t, params)})
	}
	low, _, _ := lowerQuestion([]byte(aLgo))
	src := aLgo
	if ext == "go" {
		src = string(low)
	}
	operand := func(text string) Range {
		return span(shift(findPos(t, text, "ReadFile(path)", 0), len("ReadFile(")), len("path"))
	}
	dir := t.TempDir()
	var uris, backend []string
	versions := []int{31, 42, 53}
	open := func(i int, text string) {
		notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
			"uri": uris[i], "version": versions[i], "languageId": ext, "text": text,
		}})
	}
	for i, name := range []string{"a", "b", "c"} {
		path := filepath.Join(dir, name+"."+ext)
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		uris = append(uris, pathURI(path))
		if ext == "lgo" {
			backend = append(backend, pathURI(virtualPath(path)))
		} else {
			backend = append(backend, pathURI(path))
		}
		open(i, src)
	}
	params := map[string]any{"textDocument": map[string]any{"uri": uris[0]}}
	if method == "textDocument/codeAction" {
		params["range"] = operand(src)
		params["context"] = map[string]any{"diagnostics": []any{}}
	} else {
		params["position"] = operand(src).Start
		params["newName"] = "filePath"
	}
	id := json.RawMessage("7")
	p.fromClient(t.Context(), &message{ID: id, Method: method, Params: toJSON(t, params)})
	revisions := backendEditVersions(t, p, method, backend)
	reply := toJSON(t, c.result(backend, revisions, operand(string(low))))
	switch event {
	case "changeB", "changeC":
		i := 1
		if event == "changeC" {
			i = 2
		}
		notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": uris[i], "version": versions[i] + 1},
			"contentChanges": []any{map[string]any{"text": "// shifted\n" + src}},
		})
	case "reopenA", "reopenB":
		i := 0
		if event == "reopenB" {
			i = 1
		}
		notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uris[i]}})
		open(i, "// reopened\n"+src)
	case "cancel":
		notify("$/cancelRequest", map[string]any{"id": id})
	}
	p.fromServer(t.Context(), &message{ID: id, Result: reply})
	c.checkReply(t, p, c.result(uris, versions, operand(src)))
}

func backendEditVersions(t *testing.T, p *Proxy, method string, backend []string) []int {
	opened := make(map[string]int)
	forwarded := false
	for len(p.toServer) != 0 {
		m := <-p.toServer
		if m.Method == "textDocument/didOpen" {
			var doc didOpenParams
			if err := json.Unmarshal(m.Params, &doc); err != nil {
				t.Fatal(err)
			}
			opened[doc.TextDocument.URI] = doc.TextDocument.Version
		}
		if m.Method == method && string(m.ID) == "7" {
			forwarded = true
		}
	}
	if !forwarded {
		t.Fatal("request never reached the backend")
	}
	var revisions []int
	for _, uri := range backend[:2] {
		v, ok := opened[uri]
		if !ok {
			t.Fatalf("backend never opened %s", uri)
		}
		revisions = append(revisions, v)
	}
	return revisions
}

func (c workspaceEditCase) result(targets []string, revisions []int, r Range) any {
	return c.resultWithRanges(targets, revisions, []Range{r, r})
}

func (c workspaceEditCase) resultWithRanges(targets []string, revisions []int, ranges []Range) any {
	workspace := map[string]any{}
	if c.form == "changes" {
		workspace[c.form] = map[string]any{
			targets[0]: []any{map[string]any{"range": ranges[0], "newText": "filePath"}},
			targets[1]: []any{map[string]any{"range": ranges[1], "newText": "filePath"}},
		}
	} else {
		var changes []any
		for i, uri := range targets[:2] {
			edits := []any{map[string]any{"range": ranges[i], "newText": "filePath"}}
			changes = append(changes, map[string]any{
				"textDocument": map[string]any{"uri": uri, "version": revisions[i]},
				"edits":        edits,
			})
		}
		workspace[c.form] = changes
	}
	if c.method == "textDocument/rename" {
		return workspace
	}
	return []any{map[string]any{"title": "Rename path", "edit": workspace}}
}

func (c workspaceEditCase) checkReply(t *testing.T, p *Proxy, want any) {
	for len(p.toClient) != 0 {
		m := <-p.toClient
		if string(m.ID) != "7" {
			continue
		}
		switch c.event {
		case "fresh", "changeC":
			sameJSON(t, "fresh workspace edit", m.Result, want)
		case "cancel":
			var e struct{ Code int }
			if json.Unmarshal(m.Error, &e) != nil || e.Code != codeRequestCancelled || len(m.Result) != 0 {
				t.Fatalf("want cancellation, got error %s result %s", m.Error, m.Result)
			}
		default:
			if len(m.Error) != 0 && len(m.Result) == 0 || string(m.Result) == "null" {
				return
			}
			if c.method == "textDocument/codeAction" {
				sameJSON(t, "stale action", m.Result, []any{})
			} else {
				t.Fatalf("stale rename returned %s, want null or error", m.Result)
			}
		}
		return
	}
	t.Fatal("no response to workspace edit request")
}

func TestProxyWorkspaceEditSnapshotOutsideRoot(t *testing.T) {
	for _, method := range []string{"textDocument/codeAction", "textDocument/rename"} {
		for _, form := range []string{"changes", "documentChanges"} {
			for _, event := range []string{"fresh", "changeB", "reopenB", "closeB"} {
				t.Run(method+"/"+form+"/"+event, func(t *testing.T) {
					outsideRootCase{method, form, event}.check(t)
				})
			}
		}
	}
}

type outsideRootCase struct{ method, form, event string }

func (c outsideRootCase) check(t *testing.T) {
	wc := workspaceEditCase{ext: "lgo", method: c.method, form: c.form, event: c.event}
	p := newProxy(io.Discard, Options{Compiler: newFakeCompiler(), CodeActions: codeActionsAdapter})
	p.server = &writer{w: io.Discard}
	notify := func(method string, params any) {
		p.fromClient(t.Context(), &message{Method: method, Params: toJSON(t, params)})
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "app")
	lib := filepath.Join(dir, "lib")
	for _, d := range []string{root, lib} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	p.rememberRoots(map[string]any{"workspaceFolders": []any{map[string]any{"uri": pathURI(root)}}})
	low, _, _ := lowerQuestion([]byte(aLgo))
	src := aLgo
	operand := func(text string) Range {
		return span(shift(findPos(t, text, "ReadFile(path)", 0), len("ReadFile(")), len("path"))
	}
	aPath := filepath.Join(root, "a.lgo")
	bPath := filepath.Join(lib, "b.go")
	bText := "package lib\n\nvar ReadFile = 1\n"
	for path, text := range map[string]string{aPath: src, bPath: bText} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	uris := []string{pathURI(aPath), pathURI(bPath)}
	backend := []string{pathURI(virtualPath(aPath)), uris[1]}
	versions := []int{31, 42}
	openB := func(text string) {
		notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
			"uri": uris[1], "version": versions[1], "languageId": "go", "text": text,
		}})
	}
	notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{
		"uri": uris[0], "version": versions[0], "languageId": "lgo", "text": src,
	}})
	openB(bText)
	params := map[string]any{"textDocument": map[string]any{"uri": uris[0]}}
	if c.method == "textDocument/codeAction" {
		params["range"] = operand(src)
		params["context"] = map[string]any{"diagnostics": []any{}}
	} else {
		params["position"] = operand(src).Start
		params["newName"] = "filePath"
	}
	id := json.RawMessage("7")
	p.fromClient(t.Context(), &message{ID: id, Method: c.method, Params: toJSON(t, params)})
	revisions := backendEditVersions(t, p, c.method, backend)
	reply := toJSON(t, wc.result(backend, revisions, operand(string(low))))
	switch c.event {
	case "changeB":
		notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": uris[1], "version": versions[1] + 1},
			"contentChanges": []any{map[string]any{"text": "// shifted\n" + bText}},
		})
	case "reopenB":
		notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uris[1]}})
		openB("// reopened\n" + bText)
	case "closeB":
		notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": uris[1]}})
	}
	p.fromServer(t.Context(), &message{ID: id, Result: reply})
	wc.checkReply(t, p, wc.resultWithRanges(uris, versions, []Range{operand(src), operand(string(low))}))
}

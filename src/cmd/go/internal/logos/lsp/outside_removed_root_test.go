// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	jsonv2 "encoding/json/v2"
)

func TestRemovedRootModuleDocuments(t *testing.T) {
	f := newFixture(t, map[string]string{"sub/x.lgo": aLgo}, fixtureOptions{})
	removed, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := []struct {
		uri, languageID, openText, changeText string
	}{
		{pathURI(filepath.Join(removed, "go.mod")), "go.mod",
			"module example.com/removed\n\ngo 1.25\n",
			"module example.com/removed\n\ngo 1.26\n"},
		{pathURI(filepath.Join(removed, "go.work")), "go.work",
			"go 1.25\n\nuse .\n",
			"go 1.26\n\nuse (\n\t./sub\n)\n"},
	}
	for _, doc := range docs {
		path, err := uriPath(doc.uri)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(doc.openText), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	folder := map[string]any{"uri": pathURI(removed), "name": "removed"}
	changeFolders := func(added, removedFolders []any) {
		f.client.notify("workspace/didChangeWorkspaceFolders", map[string]any{
			"event": map[string]any{"added": added, "removed": removedFolders},
		})
	}
	changeFolders([]any{folder}, []any{})
	for _, doc := range docs {
		f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
			URI: doc.uri, LanguageID: doc.languageID, Version: 1, Text: doc.openText,
		}})
	}
	changeFolders([]any{}, []any{folder})
	for _, doc := range docs {
		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: doc.uri, Version: 2},
			ContentChanges: []contentChange{{Text: doc.changeText}},
		})
		f.client.notify("textDocument/didSave", docParams{TextDocument: docIdentifier{URI: doc.uri}})
		f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: doc.uri}})
	}
	f.sync()

	got := map[string][]string{}
	for _, m := range f.received() {
		switch m.Method {
		case "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave", "textDocument/didClose":
		default:
			continue
		}
		var params struct {
			TextDocument   textDocumentItem `json:"textDocument"`
			ContentChanges []contentChange  `json:"contentChanges"`
		}
		if err := jsonv2.Unmarshal(m.Params, &params); err != nil {
			t.Fatal(err)
		}
		text := ""
		switch m.Method {
		case "textDocument/didOpen":
			text = params.TextDocument.Text
		case "textDocument/didChange":
			if len(params.ContentChanges) != 1 {
				t.Fatalf("gopls received %d changes at %q, want 1", len(params.ContentChanges), params.TextDocument.URI)
			}
			text = params.ContentChanges[0].Text
		}
		got[params.TextDocument.URI] = append(got[params.TextDocument.URI],
			m.Method+"|"+strconv.Itoa(params.TextDocument.Version)+"|"+text)
	}
	for _, doc := range docs {
		want := []string{
			"textDocument/didOpen|1|" + doc.openText,
			"textDocument/didChange|2|" + doc.changeText,
			"textDocument/didSave|0|",
			"textDocument/didClose|0|",
		}
		if !reflect.DeepEqual(got[doc.uri], want) {
			t.Errorf("gopls received %q at %q, want %q", got[doc.uri], doc.uri, want)
		}
	}
}

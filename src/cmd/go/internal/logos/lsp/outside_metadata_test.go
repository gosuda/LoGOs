// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"path/filepath"
	"reflect"
	"strconv"
	"testing"

	jsonv2 "encoding/json/v2"
)

func TestOutsideModuleDocumentsForwarded(t *testing.T) {
	f := newFixture(t, map[string]string{"sub/x.lgo": aLgo}, fixtureOptions{})
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := []struct {
		uri, languageID, openText, changeText string
	}{
		{pathURI(filepath.Join(outside, "go.mod")), "go.mod",
			"module example.com/outside\n\ngo 1.25\n",
			"module example.com/outside\n\ngo 1.26\n"},
		{pathURI(filepath.Join(outside, "go.work")), "go.work",
			"go 1.25\n\nuse .\n",
			"go 1.26\n\nuse (\n\t./sub\n)\n"},
	}
	notesURI := pathURI(filepath.Join(outside, "notes.txt"))
	notifyOpenChange := func(uri, languageID, openText, changeText string) {
		f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
			URI: uri, LanguageID: languageID, Version: 1, Text: openText,
		}})
		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: uri, Version: 2},
			ContentChanges: []contentChange{{Text: changeText}},
		})
	}
	for _, doc := range docs {
		notifyOpenChange(doc.uri, doc.languageID, doc.openText, doc.changeText)
		f.client.call("textDocument/formatting", map[string]any{
			"textDocument": map[string]any{"uri": doc.uri},
			"options":      map[string]any{"tabSize": 4, "insertSpaces": true},
		})
		f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: doc.uri}})
	}
	notifyOpenChange(notesURI, "plaintext", "notes\n", "edited notes\n")
	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: notesURI}})
	f.sync()

	got := map[string][]string{}
	for _, m := range f.received() {
		switch m.Method {
		case "textDocument/didOpen", "textDocument/didChange", "textDocument/formatting", "textDocument/didClose":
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
		uri := params.TextDocument.URI
		got[uri] = append(got[uri], m.Method+"|"+strconv.Itoa(params.TextDocument.Version)+"|"+text)
	}

	for _, doc := range docs {
		want := []string{
			"textDocument/didOpen|1|" + doc.openText,
			"textDocument/didChange|2|" + doc.changeText,
			"textDocument/formatting|0|",
			"textDocument/didClose|0|",
		}
		if !reflect.DeepEqual(got[doc.uri], want) {
			t.Errorf("gopls received %q at %q, want %q", got[doc.uri], doc.uri, want)
		}
	}
	if events := got[notesURI]; len(events) != 0 {
		t.Errorf("gopls received %q at untracked non-module URI %q, want none", events, notesURI)
	}
}

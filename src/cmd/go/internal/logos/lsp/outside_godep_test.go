// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	jsonv2 "encoding/json/v2"
)

func TestOutsideUnsavedGoDependency(t *testing.T) {
	t.Setenv("GOWORK", "off")
	_, tc := realWorkspace(t)
	f := newFixture(t, nil, fixtureOptions{
		Script: func(string) fakeScript {
			return fakeScript{Responses: map[string]json.RawMessage{
				"textDocument/hover": json.RawMessage(`{"contents":"outside"}`),
			}}
		},
		Tune: func(f *fixture, o *Options) { o.Compiler = tc },
	})

	const appV1 = "package app\n\nimport \"example.com/outside/dep\"\n\nfunc Value() int {\n\treturn dep.OnlyUnsaved()\n}\n"
	const appV2 = "package app\n\nimport \"example.com/outside/dep\"\n\nfunc Value() int {\n\treturn dep.Renamed()\n}\n"
	const depV1 = "package dep\n\nfunc Base() int { return 1 }\n\nfunc OnlyUnsaved() int { return 42 }\n"
	const depV2 = "package dep\n\nfunc Base() int { return 1 }\n\nfunc Renamed() int { return 43 }\n"

	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	appPath := filepath.Join(outside, "app", "app.lgo")
	depPath := filepath.Join(outside, "dep", "dep.go")
	for name, content := range map[string]string{
		"app/go.mod":  "module example.com/outside/app\n\ngo 1.27\n\nrequire example.com/outside/dep v0.0.0\n\nreplace example.com/outside/dep => ../dep\n",
		"dep/go.mod":  "module example.com/outside/dep\n\ngo 1.27\n",
		"app/app.lgo": appV1,
		"dep/dep.go":  "package dep\n\nfunc Base() int { return 1 }\n",
	} {
		path := filepath.Join(outside, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	appURI, depURI := pathURI(appPath), pathURI(depPath)
	virtPath := virtualPath(appPath)

	virtualTexts := func() []string {
		var texts []string
		for _, m := range f.received() {
			if m.Method != "textDocument/didOpen" && m.Method != "textDocument/didChange" {
				continue
			}
			var params struct {
				TextDocument   textDocumentItem `json:"textDocument"`
				ContentChanges []contentChange  `json:"contentChanges"`
			}
			if err := jsonv2.Unmarshal(m.Params, &params); err != nil {
				t.Fatal(err)
			}
			path, err := uriPath(params.TextDocument.URI)
			if err != nil {
				t.Fatal(err)
			}
			if path != virtPath {
				continue
			}
			if m.Method == "textDocument/didOpen" {
				texts = append(texts, params.TextDocument.Text)
			} else if len(params.ContentChanges) != 0 {
				texts = append(texts, params.ContentChanges[0].Text)
			}
		}
		return texts
	}
	hoverCount := func() int { return len(f.receivedMethod("textDocument/hover")) }

	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: depURI, LanguageID: "go", Version: 1, Text: depV1,
	}})
	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: appURI, LanguageID: "logos", Version: 1, Text: appV1,
	}})
	pos := findPos(t, appV1, "dep.OnlyUnsaved", 0)
	if got := f.client.call("textDocument/hover", positionParams(appURI, pos)); !strings.Contains(string(got), `"outside"`) {
		t.Fatalf("hover using dep.OnlyUnsaved from the unsaved buffer answered %s, want the lowered document", got)
	}
	f.sync()
	texts := virtualTexts()
	if len(texts) == 0 || !strings.Contains(texts[len(texts)-1], "dep.OnlyUnsaved()") {
		t.Fatalf("gopls received no lowering using the unsaved dep buffer: %q", texts)
	}

	f.client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   versionedID{URI: depURI, Version: 2},
		ContentChanges: []contentChange{{Text: depV2}},
	})
	f.client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   versionedID{URI: appURI, Version: 2},
		ContentChanges: []contentChange{{Text: appV2}},
	})
	pos = findPos(t, appV2, "dep.Renamed", 0)
	if got := f.client.call("textDocument/hover", positionParams(appURI, pos)); !strings.Contains(string(got), `"outside"`) {
		t.Fatalf("hover using dep.Renamed from the changed buffer answered %s, want the lowered document", got)
	}
	f.sync()
	changed := virtualTexts()
	if len(changed) <= len(texts) || !strings.Contains(changed[len(changed)-1], "dep.Renamed()") || strings.Contains(changed[len(changed)-1], "dep.OnlyUnsaved") {
		t.Fatalf("gopls lowering did not move to the changed dep buffer: %q", changed)
	}
	hovers, texts := hoverCount(), changed

	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: depURI}})
	if resp := f.client.callMessage("textDocument/hover", positionParams(appURI, pos)); len(resp.Error) == 0 && string(resp.Result) != "null" {
		t.Errorf("hover after closing the dep buffer answered %s, want an error response or null from the disk dep source", resp.Result)
	}
	f.sync()
	if got := hoverCount(); got != hovers {
		t.Errorf("gopls received %d hovers after the dep buffer closed, want the stale %d withheld", got, hovers)
	}
	if got := virtualTexts(); len(got) != len(texts) {
		t.Errorf("gopls received %d lowerings after the dep buffer closed, want no new lowering past %d", len(got), len(texts))
	}
}

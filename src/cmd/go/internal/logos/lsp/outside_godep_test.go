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
	"strings"
	"sync"
	"testing"

	"cmd/go/internal/logos/hints"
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

	outside := writeOutsideModules(t, "dep", map[string]string{
		"app/app.lgo": appV1,
		"dep/dep.go":  "package dep\n\nfunc Base() int { return 1 }\n",
	})
	appPath := filepath.Join(outside, "app", "app.lgo")
	depPath := filepath.Join(outside, "dep", "dep.go")
	appURI, depURI := pathURI(appPath), pathURI(depPath)
	virtPath := virtualPath(appPath)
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
	texts := virtualTexts(f, virtPath)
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
	changed := virtualTexts(f, virtPath)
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
	if got := virtualTexts(f, virtPath); len(got) != len(texts) {
		t.Errorf("gopls received %d lowerings after the dep buffer closed, want no new lowering past %d", len(got), len(texts))
	}
}

// writeOutsideModules lays out, outside every workspace root, module
// example.com/outside/app replacing example.com/outside/<dep> with the
// sibling directory, plus files, and returns the parent directory.
func writeOutsideModules(t *testing.T, dep string, files map[string]string) string {
	t.Helper()
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mod := "example.com/outside/" + dep
	all := map[string]string{
		"app/go.mod":    "module example.com/outside/app\n\ngo 1.27\n\nrequire " + mod + " v0.0.0\n\nreplace " + mod + " => ../" + dep + "\n",
		dep + "/go.mod": "module " + mod + "\n\ngo 1.27\n",
	}
	maps.Copy(all, files)
	for name, content := range all {
		path := filepath.Join(outside, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return outside
}

// virtualTexts returns, in order, the texts gopls received for the
// lowered document at virt.
func virtualTexts(f *fixture, virt string) []string {
	f.t.Helper()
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
			f.t.Fatal(err)
		}
		path, err := uriPath(params.TextDocument.URI)
		if err != nil {
			f.t.Fatal(err)
		}
		if path != virt {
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

// awaitHintsStart blocks until started closes or the response to id
// arrives, and returns that response when the proxy answered without
// running the compiler hints.
func awaitHintsStart(t *testing.T, c *testClient, started <-chan struct{}, id json.RawMessage) *message {
	t.Helper()
	go func() {
		select {
		case <-started:
		case <-t.Context().Done():
			return
		}
		c.mu.Lock()
		c.cond.Broadcast()
		c.mu.Unlock()
	}()
	var answered *message
	c.waitFor("compiler hints or a hover response", func(m *message) bool {
		select {
		case <-started:
			return true
		default:
		}
		if m.isResponse() && bytes.Equal(m.ID, id) {
			answered = m
			return true
		}
		return false
	})
	return answered
}

func TestOutsideGoDependencyCompilerHints(t *testing.T) {
	t.Setenv("GOWORK", "off")
	_, tc := realWorkspace(t)
	const app = `package app

import "example.com/outside/plain"

func Value() ([]int, error) {
	n := plain.OnlyUnsaved()?
	return []int{n}, nil
}
`
	const dep = "package plain\nfunc OnlyUnsaved() (int, error) { return 42, nil }\n"
	outside := writeOutsideModules(t, "plain", map[string]string{
		"app/app.lgo": app,
		"plain/p.go":  "package plain\n\nfunc F() int { return 1 }\n",
	})
	appPath := filepath.Join(outside, "app", "app.lgo")
	depPath := filepath.Join(outside, "plain", "p.go")
	appURI, depURI := pathURI(appPath), pathURI(depPath)
	updated := strings.Replace(dep, `(int, error) { return 42`, `(string, error) { return "43"`, 1)
	restored := strings.Replace(dep, "42", "44", 1)
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	f := newFixture(t, nil, fixtureOptions{
		Script: func(string) fakeScript {
			return fakeScript{Responses: map[string]json.RawMessage{
				"textDocument/hover":     json.RawMessage(`{"contents":{"kind":"markdown","value":"gopls"}}`),
				"textDocument/inlayHint": json.RawMessage(`[]`),
			}}
		},
		Tune: func(f *fixture, o *Options) {
			o.Compiler = tc
			o.Hints = func(method string, params, report json.RawMessage) (json.RawMessage, error) {
				once.Do(func() {
					close(started)
					<-release
				})
				return hints.Serve(method, params, report)
			}
			o.HintsJSON = func(ctx context.Context, dir string, buffers map[string][]byte) (json.RawMessage, error) {
				t.Errorf("a second compiler run for the hints of %s, want the published snapshot", dir)
				return tc.Hints(ctx, dir, buffers)
			}
		},
	})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	for _, item := range []textDocumentItem{
		{URI: depURI, LanguageID: "go", Version: 1, Text: dep},
		{URI: appURI, LanguageID: "logos", Version: 1, Text: app},
	} {
		f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: item})
	}
	f.sync()
	if texts := virtualTexts(f, virtualPath(appPath)); len(texts) == 0 || !strings.Contains(texts[len(texts)-1], "plain.OnlyUnsaved()") {
		t.Fatalf("gopls received no lowering using the unsaved dependency buffer: %q", texts)
	}
	params := positionParams(appURI, shift(findPos(t, app, "plain.OnlyUnsaved()?", 0), len("plain.OnlyUnsaved()")))
	id := f.client.request("textDocument/hover", params)
	if m := awaitHintsStart(t, f.client, started, id); m != nil {
		t.Fatalf("hover answered %s (error %s) without formatting compiler hints", m.Result, m.Error)
	}
	f.client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   versionedID{URI: depURI, Version: 2},
		ContentChanges: []contentChange{{Text: updated}},
	})
	f.sync()
	unblock()
	stale := f.client.await("textDocument/hover", id)
	if !strings.Contains(string(stale.Result), "gopls") || strings.Contains(string(stale.Result), "**Lowered**") {
		t.Fatalf("superseded hover = %s, want only gopls", stale.Result)
	}
	f.client.call("textDocument/hover", params)
	f.client.notification(func(m map[string]any) bool {
		return m["uri"] == appURI && strings.Contains(string(toJSON(t, m["diagnostics"])), "type string")
	})
	f.client.notify("textDocument/didChange", didChangeParams{
		TextDocument:   versionedID{URI: depURI, Version: 3},
		ContentChanges: []contentChange{{Text: restored}},
	})
	hover := f.client.call("textDocument/hover", params)
	if !strings.Contains(string(hover), "**Lowered**") || !strings.Contains(string(hover), "plain.OnlyUnsaved") {
		t.Errorf("hover lacks compiler lowering for the unsaved function: %s", hover)
	}
	inlay := f.client.call("textDocument/inlayHint", map[string]any{
		"textDocument": docIdentifier{URI: appURI},
		"range":        Range{End: Position{Line: 8}},
	})
	var items []struct {
		Label    string   `json:"label"`
		Position Position `json:"position"`
	}
	if err := json.Unmarshal(inlay, &items); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		if item.Position.Line == 6 && (item.Label == "[heap]" || item.Label == "[stack]" || item.Label == "[arena]" || item.Label == "[rodata]") {
			return
		}
	}
	t.Errorf("missing allocation hint for returned slice: %s", inlay)
}

func TestOutsideGoDependencyOpenedAfterFailedHover(t *testing.T) {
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

	const app = "package app\n\nimport \"example.com/outside/dep\"\n\nfunc Value() int {\n\treturn dep.OnlyUnsaved()\n}\n"
	const dep = "package dep\n\nfunc OnlyUnsaved() int { return 42 }\n"

	outside := writeOutsideModules(t, "dep", map[string]string{
		"app/app.lgo": app,
	})
	appPath := filepath.Join(outside, "app", "app.lgo")
	depPath := filepath.Join(outside, "dep", "dep.go")
	appURI, depURI := pathURI(appPath), pathURI(depPath)
	virtPath := virtualPath(appPath)

	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: appURI, LanguageID: "logos", Version: 1, Text: app,
	}})
	pos := findPos(t, app, "dep.OnlyUnsaved", 0)
	f.client.callMessage("textDocument/hover", positionParams(appURI, pos))
	f.sync()

	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: depURI, LanguageID: "go", Version: 1, Text: dep,
	}})
	if got := f.client.call("textDocument/hover", positionParams(appURI, pos)); !strings.Contains(string(got), `"outside"`) {
		t.Fatalf("hover using dep.OnlyUnsaved opened after a failed hover answered %s, want the lowered document", got)
	}
	f.sync()
	texts := virtualTexts(f, virtPath)
	if len(texts) == 0 || !strings.Contains(texts[len(texts)-1], "dep.OnlyUnsaved()") {
		t.Fatalf("gopls received no lowering using the dep buffer opened after a failed hover: %q", texts)
	}
}

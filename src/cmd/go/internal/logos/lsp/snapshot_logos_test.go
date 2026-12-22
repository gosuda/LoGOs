// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"internal/testenv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"cmd/go/internal/logos/hints"
)

func snapshotFixture(t *testing.T, serve HintsFunc) (*fixture, func(int)) {
	t.Helper()
	testenv.MustHaveGoBuild(t)
	t.Setenv("GOFLAGS", "")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", "off")
	tc, logPath := wrappingToolchain(t)
	f := newFixture(t, map[string]string{
		"go.mod":        "module example.com/snapshot\n\ngo 1.27\n",
		"a/a.lgo":       workspaceA + "\nvar _ = siblingValue\n",
		"a/sibling.lgo": "package a\n\nconst siblingValue = 1\n",
		"b/b.lgo":       strings.Replace(workspaceA, "package a", "package b", 1),
	}, fixtureOptions{
		Tune: func(_ *fixture, o *Options) {
			o.Compiler = tc
			o.HintsJSON = tc.Hints
			o.Hints = serve
		},
	})
	return f, func(want int) {
		t.Helper()
		argv, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(strings.Split(strings.TrimSpace(string(argv)), "\n")); got != want {
			t.Fatalf("list invocations = %d, want %d: %s", got, want, argv)
		}
	}
}

func TestProxyLivePackagesShareCompilerResults(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{}, 2)
	defer close(release)
	f, wantRuns := snapshotFixture(t, func(method string, params, report json.RawMessage) (json.RawMessage, error) {
		started <- struct{}{}
		<-release
		return hints.Serve(method, params, report)
	})
	f.open("a/a.lgo", 1)
	f.open("b/b.lgo", 1)
	pos := shift(findPos(t, workspaceA, "ReadFile(path)?", 0), len("ReadFile("))
	const hover = "textDocument/hover"
	for _, file := range []string{"a/a.lgo", "b/b.lgo"} {
		params := positionParams(f.uri(file), pos)
		ids := []json.RawMessage{f.client.request(hover, params), f.client.request(hover, params)}
		timeout := time.After(waitLimit)
		for range ids {
			select {
			case <-started:
			case <-timeout:
				t.Fatalf("%s: concurrent hovers did not both reach the hints adapter", file)
			}
		}
		for range ids {
			release <- struct{}{}
		}
		for _, id := range ids {
			m := f.client.await(hover, id)
			if len(m.Error) != 0 || !strings.Contains(string(m.Result), "os.ReadFile") {
				t.Errorf("%s hover lacks compiler lowering: result %s, error %s", file, m.Result, m.Error)
			}
		}
		wantRuns(2)
	}
}

func TestProxyRetiresCompilerResultsOnLastClose(t *testing.T) {
	started, release := make(chan json.RawMessage, 1), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	f, wantRuns := snapshotFixture(t, func(method string, params, report json.RawMessage) (json.RawMessage, error) {
		result, err := hints.Serve(method, params, report)
		started <- result
		<-release
		return result, err
	})
	defer resume()
	const file = "a/a.lgo"
	f.open(file, 1)
	pos := shift(findPos(t, workspaceA, "ReadFile(path)?", 0), len("ReadFile("))
	id := f.client.request("textDocument/hover", positionParams(f.uri(file), pos))
	select {
	case result := <-started:
		if !strings.Contains(string(result), "os.ReadFile") {
			t.Fatalf("initial hover lacks compiler lowering: %s", result)
		}
	case <-time.After(waitLimit):
		t.Fatal("hover never reached the hints adapter")
	}
	wantRuns(1)
	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: f.uri(file)}})
	f.sync()
	const sibling = "a/sibling.lgo"
	if err := os.WriteFile(f.path(sibling), []byte("package a\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	f.client.notify("workspace/didChangeWatchedFiles", map[string]any{
		"changes": []any{map[string]any{"uri": f.uri(sibling), "type": 2}},
	})
	f.sync()
	wantRuns(1)
	f.open(file, 1)
	f.client.call("logos/snapshotCounts", map[string]any{})
	resume()
	if m := f.client.await("textDocument/hover", id); strings.Contains(string(m.Result), "os.ReadFile") {
		t.Errorf("retired hover leaked into the reopened document: %s", m.Result)
	}
	wantRuns(2)
	published := f.client.notification(func(m map[string]any) bool {
		items, _ := m["diagnostics"].([]any)
		return m["uri"] == f.uri(file) && len(items) > 0
	})
	for _, item := range published["diagnostics"].([]any) {
		message, _ := item.(map[string]any)["message"].(string)
		if strings.Contains(message, "undefined: siblingValue") {
			return
		}
	}
	t.Fatalf("reopened diagnostics lack undefined siblingValue: %v", published)
}

func TestProxyPendingGoHintsAcrossReopen(t *testing.T) {
	root, tc := realWorkspace(t)
	path := filepath.Join(root, "gomod", "plain", "p.go")
	uri := pathURI(path)
	p := newProxy(discardWriter{}, Options{Compiler: tc, HintsJSON: tc.Hints, Hints: hints.Serve})
	p.server = &writer{w: discardWriter{}}
	open := &message{Method: "textDocument/didOpen", Params: toJSON(t, didOpenParams{
		TextDocument: textDocumentItem{URI: uri, Version: 1, LanguageID: "go", Text: "package plain\n\nfunc F(v int) []int { return []int{v} }\n"},
	})}
	params := toJSON(t, map[string]any{
		"textDocument": docIdentifier{URI: uri},
		"range":        Range{End: Position{Line: 10}},
	})
	request := func(id string) {
		p.fromClient(t.Context(), &message{ID: json.RawMessage(id), Method: "textDocument/inlayHint", Params: params})
	}
	reply := func(id string) json.RawMessage {
		t.Helper()
		p.fromServer(t.Context(), &message{ID: json.RawMessage(id), Result: json.RawMessage(`[]`)})
		timeout := time.After(waitLimit)
		for {
			select {
			case m := <-p.toClient:
				if string(m.ID) == id {
					if len(m.Error) != 0 {
						t.Fatalf("request %s: %s", id, m.Error)
					}
					return m.Result
				}
			case <-timeout:
				t.Fatalf("no reply to request %s", id)
			}
		}
	}
	p.fromClient(t.Context(), open)
	request("1")
	p.fromClient(t.Context(), &message{Method: "textDocument/didClose", Params: toJSON(t, docParams{TextDocument: docIdentifier{URI: uri}})})
	p.fromClient(t.Context(), open)
	request("2")
	sameJSON(t, "retired Go request", reply("1"), []any{})
	if got := reply("2"); !strings.Contains(string(got), `"label":"[`) {
		t.Fatalf("live Go request lacks allocation hints: %s", got)
	}
}

func TestProxyPendingGoHintsAfterSavedCloseAndReopen(t *testing.T) {
	root, tc := realWorkspace(t)
	path := filepath.Join(root, "zmod", "plain", "p.go")
	uri := pathURI(path)
	if err := os.MkdirAll(filepath.Join(root, "zmod", "plain"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "lmod", "dep"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "zmod", "go.mod"), []byte("module example.com/zmod\n\ngo 1.27\n\nrequire example.com/lmod v0.0.0\n\nreplace example.com/lmod => ../lmod\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.27\n\nuse ./lmod\n\nuse ./gomod\n\nuse ./zmod\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	depPath := filepath.Join(root, "lmod", "dep", "dep.lgo")
	depURI := pathURI(depPath)
	depText := "package dep\n\nconst Value = 1\n"
	if err := os.WriteFile(depPath, []byte(depText), 0o666); err != nil {
		t.Fatal(err)
	}
	p := newProxy(discardWriter{}, Options{Compiler: tc, HintsJSON: tc.Hints, Hints: hints.Serve})
	p.server = &writer{w: discardWriter{}}
	openDep := &message{Method: "textDocument/didOpen", Params: toJSON(t, didOpenParams{
		TextDocument: textDocumentItem{URI: depURI, Version: 1, LanguageID: "logos", Text: depText},
	})}
	open := &message{Method: "textDocument/didOpen", Params: toJSON(t, didOpenParams{
		TextDocument: textDocumentItem{URI: uri, Version: 1, LanguageID: "go", Text: "package plain\n\nimport \"example.com/lmod/dep\"\n\nvar _ = dep.Value\n\nfunc F(v int) []int { return []int{v} }\n"},
	})}
	params := toJSON(t, map[string]any{
		"textDocument": docIdentifier{URI: uri},
		"range":        Range{End: Position{Line: 10}},
	})
	request := func(id string) {
		p.fromClient(t.Context(), &message{ID: json.RawMessage(id), Method: "textDocument/inlayHint", Params: params})
	}
	reply := func(id string) json.RawMessage {
		t.Helper()
		p.fromServer(t.Context(), &message{ID: json.RawMessage(id), Result: json.RawMessage(`[]`)})
		timeout := time.After(waitLimit)
		for {
			select {
			case m := <-p.toClient:
				if string(m.ID) == id {
					if len(m.Error) != 0 {
						t.Fatalf("request %s: %s", id, m.Error)
					}
					return m.Result
				}
			case <-timeout:
				t.Fatalf("no reply to request %s", id)
			}
		}
	}
	p.fromClient(t.Context(), openDep)
	p.fromClient(t.Context(), open)
	request("0")
	if got := reply("0"); !strings.Contains(string(got), `"label":"[`) {
		t.Fatalf("warmup Go request lacks allocation hints: %s", got)
	}
	p.fromClient(t.Context(), &message{Method: "textDocument/didClose", Params: toJSON(t, docParams{TextDocument: docIdentifier{URI: depURI}})})
	request("1")
	p.fromClient(t.Context(), &message{Method: "textDocument/didClose", Params: toJSON(t, docParams{TextDocument: docIdentifier{URI: uri}})})
	p.fromClient(t.Context(), open)
	request("2")
	sameJSON(t, "retired Go request", reply("1"), []any{})
	if got := reply("2"); !strings.Contains(string(got), `"label":"[`) {
		t.Fatalf("live Go request lacks allocation hints: %s", got)
	}
}

func TestProxyUnsavedCloseRefreshesCompilerResults(t *testing.T) {
	f, wantRuns := snapshotFixture(t, hints.Serve)
	const file, sibling = "a/a.lgo", "a/sibling.lgo"
	f.open(file, 1)
	f.openText(sibling, 1, "package a\n")
	f.client.call("logos/snapshotCounts", map[string]any{})
	f.client.notification(func(m map[string]any) bool {
		return m["uri"] == f.uri(file) && strings.Contains(string(toJSON(t, m["diagnostics"])), "undefined: siblingValue")
	})
	wantRuns(1)
	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: f.uri(sibling)}})
	f.client.notification(func(m map[string]any) bool {
		items, ok := m["diagnostics"].([]any)
		return m["uri"] == f.uri(file) && ok && len(items) == 0
	})
	pos := shift(findPos(t, workspaceA, "ReadFile(path)?", 0), len("ReadFile("))
	if got := f.client.call("textDocument/hover", positionParams(f.uri(file), pos)); !strings.Contains(string(got), "os.ReadFile") {
		t.Fatalf("hover after discarding sibling overlay = %s", got)
	}
	wantRuns(2)
}

func TestProxySavedCloseKeepsSiblingCompilerDiagnostics(t *testing.T) {
	f := newFixture(t, map[string]string{
		"a/a.lgo":       aLgo,
		"a/sibling.lgo": "package a\n\nconst siblingValue = 1\n",
	}, fixtureOptions{})
	aPath := f.path("a/a.lgo")
	f.comp.setDiagnostics(filepath.Dir(aPath), compilerDiag(t, diagSpec{
		Path: aPath, Severity: "deny", Message: "compiler: sibling diag",
		Start: [2]int{1, 1}, End: [2]int{1, 8},
	}))
	f.open("a/a.lgo", 1)
	f.open("a/sibling.lgo", 1)
	f.client.call("logos/snapshotCounts", map[string]any{})
	f.client.notification(func(m map[string]any) bool {
		return m["uri"] == f.uri("a/a.lgo") && strings.Contains(string(toJSON(t, m["diagnostics"])), "compiler: sibling diag")
	})
	if got := len(f.comp.lowerCalls()); got != 1 {
		t.Fatalf("lowerings = %d, want 1", got)
	}
	f.sync()
	f.client.mu.Lock()
	marker := len(f.client.msgs)
	f.client.mu.Unlock()
	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: f.uri("a/sibling.lgo")}})
	f.sync()
	if got := len(f.comp.lowerCalls()); got != 1 {
		t.Fatalf("saved close recompiled: lowerings = %d, want 1", got)
	}
	f.client.mu.Lock()
	after := slices.Clone(f.client.msgs[marker:])
	f.client.mu.Unlock()
	for _, m := range after {
		if m.Method != "textDocument/publishDiagnostics" {
			continue
		}
		v, err := decode(m.Params)
		root, _ := v.(map[string]any)
		if err != nil || root == nil || root["uri"] != f.uri("a/a.lgo") {
			continue
		}
		t.Errorf("saved close republished a/a.lgo diagnostics: %v", root["diagnostics"])
	}
}

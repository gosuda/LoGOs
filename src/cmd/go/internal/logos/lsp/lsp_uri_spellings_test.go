// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	jsonv2 "encoding/json/v2"
)

func TestProxyURISpellingsShareOneDocument(t *testing.T) {
	f := newFixture(t, map[string]string{"a/a.lgo": aLgo}, fixtureOptions{})
	aPath := f.path("a/a.lgo")
	canonical := f.uri("a/a.lgo")
	localhostURI := "file://localhost" + strings.TrimPrefix(canonical, "file://")
	encodedURI := strings.Replace(canonical, "/a.lgo", "/%61.lgo", 1)
	upperURI := "file://LOCALHOST" + strings.TrimPrefix(canonical, "file://")
	f.open("a/a.lgo", 1)
	edited2 := aLgo + "// v2\n"
	edited3 := aLgo + "// v2\n// v3\n"
	edited4 := aLgo + "// v2\n// v3\n// v4\n"
	f.client.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": localhostURI, "version": 2},
		"contentChanges": []any{map[string]any{"text": edited2}},
	})
	f.client.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": encodedURI, "version": 3},
		"contentChanges": []any{map[string]any{"text": edited3}},
	})
	f.client.notify("textDocument/didChange", map[string]any{
		"textDocument":   map[string]any{"uri": upperURI, "version": 4},
		"contentChanges": []any{map[string]any{"text": edited4}},
	})
	operand := shift(findPos(t, edited4, "ReadFile(path)?", 0), len("ReadFile("))
	f.client.call("textDocument/hover", positionParams(canonical, operand))
	calls := f.comp.lowerCalls()
	if len(calls) != 1 {
		t.Fatalf("three URI spellings compiled %d times, want the one shared run", len(calls))
	}
	buffers := f.comp.bufferCalls()
	last := buffers[len(buffers)-1]
	if len(last) != 1 {
		t.Fatalf("compile buffers hold %d documents, want the one shared document", len(last))
	}
	if string(last[aPath]) != edited4 {
		t.Errorf("hover text through the canonical spelling missed the version 4 edit through other spellings")
	}
	var got snapshotCountsResult
	if err := jsonv2.Unmarshal(f.client.call("logos/snapshotCounts", map[string]any{}), &got); err != nil {
		t.Fatal(err)
	}
	if want := map[string]int{filepath.Dir(aPath): 1}; !reflect.DeepEqual(got.Dirs, want) || got.DiagCache != 0 {
		t.Fatalf("snapshot counts = %+v, want dirs %v with an empty diagnostic cache", got, want)
	}
}

func TestProxyFileURIMappingRejectsAmbiguity(t *testing.T) {
	root := t.TempDir()
	p := initProxy(t, root)
	dir := filepath.Join(root, "sub")
	base := pathURI(dir)
	for _, ext := range []string{".lgo", ".go"} {
		backslashWant := ""
		if runtime.GOOS != "windows" {
			backslashWant = filepath.Join(root, "sub\\x"+ext)
		}
		for _, tt := range []struct{ suffix, want string }{
			{"/%78" + ext, filepath.Join(dir, "x"+ext)},
			{"/x%20%23" + ext, filepath.Join(dir, "x #"+ext)},
			{"%2fx" + ext, ""},
			{"%5Cx" + ext, backslashWant},
			{"/x" + ext + "?q=1", ""},
			{"/x" + ext + "#frag", ""},
		} {
			if got := p.docPath(base + tt.suffix); got != tt.want {
				t.Errorf("docPath(%q) = %q, want %q", base+tt.suffix, got, tt.want)
			}
		}
	}
}

func TestProxyBackslashDirectoryTracksAndForwards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a backslash is a path separator on Windows, not a name character")
	}
	root := t.TempDir()
	p := initProxy(t, root)
	notify := func(method string, params any) {
		t.Helper()
		raw, err := encode(params)
		if err != nil {
			t.Fatal(err)
		}
		p.clientNotification(t.Context(), &message{Method: method, Params: raw})
	}
	forwarded := func(method, uri string) bool {
		found := false
		for {
			select {
			case m := <-p.toServer:
				if m.Method != method {
					continue
				}
				var params struct {
					TextDocument struct {
						URI string `json:"uri"`
					} `json:"textDocument"`
				}
				if err := jsonv2.Unmarshal(m.Params, &params); err == nil && params.TextDocument.URI == uri {
					found = true
				}
			default:
				return found
			}
		}
	}
	path := filepath.Join(root, `back\slash`, "x.go")
	uri := pathURI(path)
	if !strings.Contains(uri, "%5C") {
		t.Fatalf("pathURI(%q) = %q, want a %%5C-encoded backslash", path, uri)
	}
	notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: uri, LanguageID: "go", Version: 1, Text: "package p\n",
	}})
	openForwarded := forwarded("textDocument/didOpen", uri)
	notify("textDocument/didChange", didChangeParams{
		TextDocument:   versionedID{URI: uri, Version: 2},
		ContentChanges: []contentChange{{Text: "package p // edited\n"}},
	})
	changeForwarded := forwarded("textDocument/didChange", uri)
	p.st.mu.Lock()
	var got string
	var version int
	tracked := false
	if doc := p.st.docs[path]; doc != nil {
		tracked = true
		version = doc.version
		got = string(doc.text.data)
	}
	oversized := p.st.oversized[path] != nil
	p.st.mu.Unlock()
	if !tracked || oversized || version != 2 || got != "package p // edited\n" || !openForwarded || !changeForwarded {
		t.Errorf("document in backslash directory = tracked %v, oversized %v, version %d, text %q, forwarded open %v, forwarded change %v, want tracked at version 2 with the edited text, forwarded for %q", tracked, oversized, version, got, openForwarded, changeForwarded, uri)
	}
}

func TestProxyDoesNotForwardForeignLogosNotifications(t *testing.T) {
	f := newFixture(t, map[string]string{"sub/x.lgo": aLgo}, fixtureOptions{})
	outside := pathURI(t.TempDir())
	goURI := outside + "/plain.go"
	notify := func(doc textDocumentItem) {
		f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: doc})
		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: doc.URI, Version: 2},
			ContentChanges: []contentChange{{Text: doc.Text + "// edited\n"}},
		})
		id := docParams{TextDocument: docIdentifier{URI: doc.URI}}
		f.client.notify("textDocument/didSave", id)
		f.client.notify("textDocument/didClose", id)
	}
	// Neither foreign nor ambiguous local URIs may fall through to raw forwarding.
	base := f.uri("sub")
	foreign := []string{
		"untitled:foo.lgo",
		outside + "/foreign.lgo", outside + "/encoded.%6Cgo",
		base + "%2Fx.lgo", base + "/x.lgo?q=1", base + "/x.lgo#frag",
	}
	if runtime.GOOS == "windows" {
		foreign = append(foreign, base+"%5cx.lgo")
	}
	for _, uri := range foreign {
		notify(textDocumentItem{URI: uri, LanguageID: "logos", Version: 1, Text: aLgo})
	}
	notify(textDocumentItem{URI: goURI, LanguageID: "go", Version: 1, Text: "package plain\n"})
	notify(textDocumentItem{URI: "untitled:foo.txt", LanguageID: "plaintext", Version: 1, Text: "notes"})
	f.sync()
	for _, method := range []string{"didOpen", "didChange", "didSave", "didClose"} {
		var uris []string
		for _, params := range f.receivedMethod("textDocument/" + method) {
			doc, _ := params["textDocument"].(map[string]any)
			uri, _ := doc["uri"].(string)
			uris = append(uris, uri)
		}
		if want := []string{goURI, "untitled:foo.txt"}; !reflect.DeepEqual(uris, want) {
			t.Errorf("gopls received %s for %q, want %q", method, uris, want)
		}
	}
}

func TestProxyOutsideWorkspaceGoVersions(t *testing.T) {
	f := newFixture(t, map[string]string{"sub/x.lgo": aLgo}, fixtureOptions{})
	uri := pathURI(filepath.Join(t.TempDir(), "plain.go"))
	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: uri, LanguageID: "go", Version: 1, Text: "package plain\n",
	}})
	for _, version := range []int{3, 2, 3, 4} {
		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: uri, Version: version},
			ContentChanges: []contentChange{{Text: "package plain\n// edited\n"}},
		})
	}
	f.sync()

	var versions []int
	for _, m := range f.received() {
		if m.Method != "textDocument/didChange" {
			continue
		}
		var params didChangeParams
		if err := jsonv2.Unmarshal(m.Params, &params); err != nil {
			t.Fatal(err)
		}
		if params.TextDocument.URI == uri {
			versions = append(versions, params.TextDocument.Version)
		}
	}
	if want := []int{3, 4}; !reflect.DeepEqual(versions, want) {
		t.Errorf("gopls received didChange versions %v for %q, want %v", versions, uri, want)
	}
}

func TestProxyKeepsRealGoSiblingUnshadowed(t *testing.T) {
	const realGo = "package a\n\nfunc Sibling() int { return 42 }\n"
	for _, tt := range []struct{ name, goFile string }{
		{"distinct", "a/plain.go"},
		{"same stem", "a/a.go"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t, map[string]string{tt.goFile: realGo, "a/a.lgo": aLgo}, fixtureOptions{})
			f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
				URI: f.uri(tt.goFile), LanguageID: "go", Version: 1, Text: realGo,
			}})
			f.open("a/a.lgo", 1)
			f.sync()
			f.client.notify("textDocument/didChange", didChangeParams{
				TextDocument:   versionedID{URI: f.uri("a/a.lgo"), Version: 2},
				ContentChanges: []contentChange{{Text: aLgo + "// edited\n"}},
			})
			f.sync()

			realOpens := 0
			var virtual string
			var edited bool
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
				doc := params.TextDocument
				path, err := uriPath(doc.URI)
				if err != nil {
					t.Fatal(err)
				}
				if path == f.path(tt.goFile) {
					if m.Method != "textDocument/didOpen" || doc.Text != realGo {
						t.Errorf("lowering overwrote the real Go sibling: %s %s", m.Method, m.Params)
					} else {
						realOpens++
					}
					continue
				}
				text := doc.Text
				if m.Method == "textDocument/didOpen" {
					virtual = path
				} else {
					if path != virtual || len(params.ContentChanges) != 1 {
						t.Fatalf("unexpected edit for virtual document %q: %s", virtual, m.Params)
					}
					text = params.ContentChanges[0].Text
					edited = strings.Contains(text, "// edited")
				}
				if isLogosPath(path) || !strings.Contains(text, "os.ReadFile(path)") || strings.Contains(text, "ReadFile(path)?") {
					t.Errorf("gopls received %s for %q without valid lowering: %q", m.Method, doc.URI, text)
				}
			}
			if realOpens != 1 {
				t.Errorf("gopls received %d opens with the real Go source, want 1", realOpens)
			}
			if !edited {
				t.Error("gopls did not receive the edited lowering alongside the real Go document")
			}
		})
	}
}

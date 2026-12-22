// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
		for _, tt := range []struct{ suffix, want string }{
			{"/%78" + ext, filepath.Join(dir, "x"+ext)},
			{"/x%20%23" + ext, filepath.Join(dir, "x #"+ext)},
			{"%2fx" + ext, ""},
			{"%5Cx" + ext, ""},
			{"/x" + ext + "?q=1", ""},
			{"/x" + ext + "#frag", ""},
		} {
			if got := p.docPath(base + tt.suffix); got != tt.want {
				t.Errorf("docPath(%q) = %q, want %q", base+tt.suffix, got, tt.want)
			}
		}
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
	for _, uri := range []string{
		outside + "/notes.txt",
		"untitled:foo.lgo",
		outside + "/foreign.lgo", outside + "/encoded.%6Cgo",
		base + "%2Fx.lgo", base + "%5cx.lgo", base + "/x.lgo?q=1", base + "/x.lgo#frag",
	} {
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

func TestProxyUntrackedOutsideGoSiblingNotShadowed(t *testing.T) {
	f := newFixture(t, map[string]string{"sub/x.lgo": aLgo}, fixtureOptions{})
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	lgoPath := filepath.Join(outside, "a.lgo")
	siblingGoPath := filepath.Join(outside, "a.go")
	virtPath := virtualPath(lgoPath)
	if err := os.WriteFile(lgoPath, []byte(aLgo), 0o644); err != nil {
		t.Fatal(err)
	}
	lgoURI := pathURI(lgoPath)
	userGoURI := pathURI(siblingGoPath)
	const userGo = "package a\n\nfunc UserSibling() int { return 42 }\n"

	inspectSibling := func() (userOpens, siblingOpens, siblingChanges, virtOpens, virtChanges int, lastOpenText, lastVirtText string) {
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
			if path == virtPath {
				if m.Method == "textDocument/didOpen" {
					virtOpens++
					lastVirtText = params.TextDocument.Text
				} else {
					virtChanges++
				}
				continue
			}
			if path != siblingGoPath {
				continue
			}
			if m.Method == "textDocument/didOpen" {
				siblingOpens++
				lastOpenText = params.TextDocument.Text
				if params.TextDocument.Text == userGo {
					userOpens++
				}
			} else {
				siblingChanges++
			}
		}
		return userOpens, siblingOpens, siblingChanges, virtOpens, virtChanges, lastOpenText, lastVirtText
	}

	// Open the user's unsaved Go sibling first, then the Logos document
	// outside the workspace, and hover over it to trigger its lowering.
	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: userGoURI, LanguageID: "go", Version: 1, Text: userGo,
	}})
	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: lgoURI, LanguageID: "logos", Version: 1, Text: aLgo,
	}})
	operand := shift(findPos(t, aLgo, "ReadFile(path)?", 0), len("ReadFile("))
	f.client.call("textDocument/hover", positionParams(lgoURI, operand))
	f.sync()

	userOpens, siblingOpens, siblingChanges, virtOpens, virtChanges, _, lastVirtText := inspectSibling()
	if siblingOpens != 1 || userOpens != 1 {
		t.Fatalf("gopls received %d opens (%d with the user text) at %q, want exactly one user open", siblingOpens, userOpens, userGoURI)
	}
	if siblingChanges != 0 {
		t.Fatalf("gopls received %d changes at the user Go URI %q, want none overwriting the user document", siblingChanges, userGoURI)
	}
	if virtOpens != 1 || virtChanges != 0 {
		t.Fatalf("gopls received %d opens and %d changes at the virtual URI %q, want exactly one open and no changes", virtOpens, virtChanges, pathURI(virtPath))
	}
	if !strings.Contains(lastVirtText, "os.ReadFile(path)") || strings.Contains(lastVirtText, "ReadFile(path)?") {
		t.Errorf("last open at the virtual URI %q did not receive the lowered text: %q", pathURI(virtPath), lastVirtText)
	}

	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: userGoURI}})
	f.client.call("textDocument/hover", positionParams(lgoURI, operand))
	f.sync()

	userOpens, siblingOpens, siblingChanges, virtOpens, virtChanges, _, lastVirtText = inspectSibling()
	if userOpens != 1 {
		t.Errorf("gopls received %d opens with the user Go text, want 1", userOpens)
	}
	if siblingOpens != 1 {
		t.Fatalf("gopls received %d opens at the sibling Go URI %q, want only the user open ever at the sibling URI", siblingOpens, userGoURI)
	}
	if siblingChanges != 0 {
		t.Fatalf("gopls received %d changes at the user Go URI %q, want none overwriting the user document", siblingChanges, userGoURI)
	}
	if virtOpens != 1 || virtChanges != 0 {
		t.Fatalf("gopls received %d opens and %d changes at the virtual URI %q, want the virtual document opened once and never restored", virtOpens, virtChanges, pathURI(virtPath))
	}
	if !strings.Contains(lastVirtText, "os.ReadFile(path)") || strings.Contains(lastVirtText, "ReadFile(path)?") {
		t.Errorf("last open at the virtual URI %q did not receive the lowered text: %q", pathURI(virtPath), lastVirtText)
	}
}

func TestProxyOutsideDiskSiblingNotShadowed(t *testing.T) {
	const userGo = "package a\n\nfunc UserB() int { return 42 }\n"
	const bLgo = `package a

import "os"

func ReadB(path string) (string, error) {
	data := os.ReadFile(path)?
	return string(data), nil
}
`
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	aPath := filepath.Join(outside, "a.lgo")
	bPath := filepath.Join(outside, "b.lgo")
	bGoPath := filepath.Join(outside, "b.go")
	if _, err := os.Lstat(bGoPath); !os.IsNotExist(err) {
		t.Fatalf("user Go sibling %q exists on disk (err=%v), want it nonexistent", bGoPath, err)
	}
	for path, content := range map[string]string{aPath: aLgo, bPath: bLgo} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	aURI := pathURI(aPath)
	bURI := pathURI(bPath)
	bGoURI := pathURI(bGoPath)
	virtBPath := virtualPath(bPath)
	virtBURI := pathURI(virtBPath)

	lowB, _, ok := lowerQuestion([]byte(bLgo))
	if !ok {
		t.Fatal("lowering b.lgo failed")
	}
	lowRange := span(findPos(t, string(lowB), "ReadB", 0), len("ReadB"))
	wantRange := span(findPos(t, bLgo, "ReadB", 0), len("ReadB"))

	f := newFixture(t, map[string]string{"sub/x.lgo": aLgo}, fixtureOptions{
		Script: func(root string) fakeScript {
			return fakeScript{
				Responses: map[string]json.RawMessage{
					"textDocument/definition": toJSON(t, []any{
						map[string]any{"uri": virtBURI, "range": lowRange},
					}),
				},
			}
		},
	})

	inspectB := func() (userOpens, opens, changes, virtOpens, virtChanges int, lastOpen, lastVirt string) {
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
			if path == virtBPath {
				if m.Method == "textDocument/didOpen" {
					virtOpens++
					lastVirt = params.TextDocument.Text
				} else {
					virtChanges++
				}
				continue
			}
			if path != bGoPath {
				continue
			}
			if m.Method == "textDocument/didOpen" {
				opens++
				lastOpen = params.TextDocument.Text
				if params.TextDocument.Text == userGo {
					userOpens++
				}
			} else {
				changes++
			}
		}
		return userOpens, opens, changes, virtOpens, virtChanges, lastOpen, lastVirt
	}

	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: bGoURI, LanguageID: "go", Version: 1, Text: userGo,
	}})
	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: aURI, LanguageID: "logos", Version: 1, Text: aLgo,
	}})
	operand := shift(findPos(t, aLgo, "ReadFile(path)?", 0), len("ReadFile("))
	f.client.call("textDocument/hover", positionParams(aURI, operand))
	f.sync()

	userOpens, opens, changes, virtOpens, virtChanges, _, lastVirt := inspectB()
	if opens != 1 || userOpens != 1 {
		t.Fatalf("while b.go was reserved gopls received %d opens (%d with the user text) at %q, want exactly one user open", opens, userOpens, bGoURI)
	}
	if changes != 0 {
		t.Fatalf("virtual lowering overwrote the reserved b.go: %d changes", changes)
	}
	if virtOpens != 1 || virtChanges != 0 {
		t.Fatalf("gopls received %d opens and %d changes at the virtual URI %q, want exactly one open and no changes", virtOpens, virtChanges, virtBURI)
	}
	if !strings.Contains(lastVirt, "func ReadB") || !strings.Contains(lastVirt, "os.ReadFile(path)") || strings.Contains(lastVirt, "ReadFile(path)?") {
		t.Errorf("open at the virtual URI %q is not the b.lgo lowering: %q", virtBURI, lastVirt)
	}

	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: bGoURI}})
	f.client.call("textDocument/hover", positionParams(aURI, operand))
	f.sync()

	userOpens, opens, changes, virtOpens, virtChanges, _, lastVirt = inspectB()
	if opens != 1 || userOpens != 1 {
		t.Fatalf("gopls received %d opens (%d with the user text) at %q, want only the user open ever at %q", opens, userOpens, bGoURI, bGoURI)
	}
	if changes != 0 {
		t.Fatalf("gopls received %d changes at the user Go URI %q, want none overwriting the user document", changes, bGoURI)
	}
	if virtOpens != 1 || virtChanges != 0 {
		t.Fatalf("gopls received %d opens and %d changes at the virtual URI %q, want the virtual document opened once, never restored", virtOpens, virtChanges, virtBURI)
	}
	if !strings.Contains(lastVirt, "func ReadB") || !strings.Contains(lastVirt, "os.ReadFile(path)") || strings.Contains(lastVirt, "ReadFile(path)?") {
		t.Errorf("open at the virtual URI %q is not the b.lgo lowering: %q", virtBURI, lastVirt)
	}
	res := f.client.call("textDocument/definition", positionParams(aURI, operand))
	sameJSON(t, "definition through the virtual sibling", res, []any{
		map[string]any{"uri": bURI, "range": wantRange},
	})
}

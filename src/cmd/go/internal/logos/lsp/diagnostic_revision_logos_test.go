// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"testing"
)

func revisionNotification(uri string, version int, text string) *message {
	items := `[]`
	if text != "" {
		items = fmt.Sprintf(`[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":7}},"message":%q}]`, text)
	}
	v := ""
	if version != 0 {
		v = fmt.Sprintf(`,"version":%d`, version)
	}
	return &message{Method: "textDocument/publishDiagnostics", Params: json.RawMessage(fmt.Sprintf(`{"uri":%q,"diagnostics":%s%s}`, uri, items, v))}
}

type revisionPublication struct {
	URI         string
	Version     *int
	Diagnostics []struct{ Message string }
}

func revisionOutput(t *testing.T, p *Proxy) []revisionPublication {
	t.Helper()
	var out []revisionPublication
	for len(p.toClient) != 0 {
		m := <-p.toClient
		p.clientDelivered()
		var pub revisionPublication
		if m.Method != "textDocument/publishDiagnostics" || json.Unmarshal(m.Params, &pub) != nil || pub.Diagnostics == nil {
			t.Fatalf("invalid diagnostics publication: %+v", m)
		}
		out = append(out, pub)
	}
	return out
}

func TestDiagnosticRevision(t *testing.T) {
	for _, file := range []string{"a.go", "a.lgo"} {
		t.Run(file, func(t *testing.T) {
			p := newProxy(io.Discard, Options{})
			path := filepath.Join(t.TempDir(), file)
			uri := pathURI(path)
			serverURI, version := uri, 2
			p.st.setDoc(uri, path, 2, newText([]byte(aLgo)))
			if isLogosPath(path) {
				low, edits, ok := lowerQuestion([]byte(aLgo))
				if !ok {
					t.Fatal("fixture did not lower")
				}
				pm, err := newPosMap([]byte(aLgo), low, edits)
				if err != nil {
					t.Fatal(err)
				}
				lw := &lowered{src: path, virt: virtualPath(path), pm: pm, fresh: true}
				p.files[path] = lw
				p.pruneLocked(map[string]bool{path: true})
				serverURI, version = lw.virtURI(), 7
				p.virt[lw.virt] = &virtDoc{lw: lw, version: version}
			}
			u := p.st.unitFor(path)
			d := Diagnostic{File: path, Message: "compiler"}
			d.Span.StartLine, d.Span.StartCol = 1, 1
			d.Span.EndLine, d.Span.EndCol = 1, 8
			u.diags, u.diagVersions = []Diagnostic{d}, map[string]int{path: 2}
			check := func(want ...string) {
				t.Helper()
				out := revisionOutput(t, p)
				if len(out) != 1 || out[0].URI != uri || out[0].Version == nil || *out[0].Version != 2 {
					t.Fatalf("want one publication for %s at v2, got %+v", uri, out)
				}
				var got []string
				for _, item := range out[0].Diagnostics {
					got = append(got, item.Message)
				}
				slices.Sort(got)
				if !slices.Equal(got, want) {
					t.Errorf("messages = %q, want %q", got, want)
				}
			}
			p.serverDiagnostics(revisionNotification(serverURI, version, "fresh"))
			check("compiler", "fresh")
			for _, stale := range []string{"old", ""} {
				p.serverDiagnostics(revisionNotification(serverURI, version-1, stale))
				p.publishAll()
				if out := revisionOutput(t, p); len(out) != 0 {
					t.Errorf("stale %q changed client diagnostics: %+v", stale, out)
				}
				if params, n := p.diagnosticsParams(uri); n != 2 {
					t.Errorf("stale %q displaced current diagnostics: %v", stale, params)
				}
			}
			p.serverDiagnostics(revisionNotification(serverURI, version, ""))
			check("compiler")
			p.serverDiagnostics(revisionNotification(serverURI, 0, "unversioned"))
			check("compiler", "unversioned")
		})
	}
}

func TestDiagnosticRevisionChangeClose(t *testing.T) {
	p := newProxy(io.Discard, Options{})
	path := filepath.Join(t.TempDir(), "a.go")
	uri := pathURI(path)
	p.st.setDoc(uri, path, 1, newText([]byte("package a\n")))
	p.serverDiagnostics(revisionNotification(uri, 1, "before edit"))
	if out := revisionOutput(t, p); len(out) != 1 || len(out[0].Diagnostics) != 1 {
		t.Fatalf("missing initial publication: %+v", out)
	}
	ctx := t.Context()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 8 {
			p.publishAll()
		}
	}()
	p.didChange(&message{Method: "textDocument/didChange", Params: json.RawMessage(fmt.Sprintf(`{"textDocument":{"uri":%q,"version":2},"contentChanges":[{"text":"package b\n"}]}`, uri))})
	p.publishAll()
	p.didClose(ctx, &message{Method: "textDocument/didClose", Params: json.RawMessage(fmt.Sprintf(`{"textDocument":{"uri":%q}}`, uri))})
	<-done
	cleared := false
	for _, pub := range revisionOutput(t, p) {
		if pub.URI != uri || len(pub.Diagnostics) != 0 {
			t.Errorf("old diagnostic republished after edit: %+v", pub)
		} else if pub.Version != nil && *pub.Version == 2 {
			cleared = true
		}
	}
	if !cleared || p.st.open(path) {
		t.Error("expected a v2 clear before close and a closed buffer afterward")
	}
}

func TestDiagnosticRevisionEviction(t *testing.T) {
	p := newProxy(io.Discard, Options{})
	const publicationsAndClears = 2 * (maxDiagURIs + 2)
	p.toClient = make(chan *message, publicationsAndClears)
	dir := t.TempDir()
	path := filepath.Join(dir, "open.go")
	open := pathURI(path)
	p.st.setDoc(open, path, 2, newText([]byte("package a\n")))
	p.serverDiagnostics(revisionNotification(open, 2, "open"))
	closed := make(map[string]bool)
	for i := range maxDiagURIs + 1 {
		uri := pathURI(filepath.Join(dir, fmt.Sprintf("%d.go", i)))
		closed[uri] = true
		p.serverDiagnostics(revisionNotification(uri, 0, "closed"))
	}
	if len(p.srvDiags) > maxDiagURIs || len(p.sent) > maxDiagURIs {
		t.Errorf("unbounded diagnostic state: payloads=%d sent=%d", len(p.srvDiags), len(p.sent))
	}
	events := make(map[string][]string)
	for _, pub := range revisionOutput(t, p) {
		if !closed[pub.URI] {
			continue
		}
		if pub.Version != nil {
			t.Errorf("closed URI stamped with version %d", *pub.Version)
		}
		if len(pub.Diagnostics) == 0 {
			events[pub.URI] = append(events[pub.URI], "clear")
		} else {
			events[pub.URI] = append(events[pub.URI], pub.Diagnostics[0].Message)
		}
	}
	evicted := 0
	for uri := range closed {
		want := []string{"closed"}
		if _, ok := p.srvDiags[uri]; !ok {
			evicted++
			want = []string{"closed", "clear"}
		}
		if !slices.Equal(events[uri], want) {
			t.Errorf("closed URI %s events = %q, want %q", uri, events[uri], want)
		}
	}
	if evicted == 0 {
		t.Error("expected at least one evicted closed URI")
	}
	if params, n := p.diagnosticsParams(open); n != 1 {
		t.Errorf("eviction lost open diagnostics: %v", params)
	}
}

func TestDiagnosticRevisionOutsideRoots(t *testing.T) {
	p := newProxy(io.Discard, Options{})
	dir := t.TempDir()
	p.roots = []string{filepath.Join(dir, "app")}
	path := filepath.Join(dir, "lib", "a.lgo")
	low, edits, ok := lowerQuestion([]byte(aLgo))
	if !ok {
		t.Fatal("fixture did not lower")
	}
	pm, err := newPosMap([]byte(aLgo), low, edits)
	if err != nil {
		t.Fatal(err)
	}
	lw := &lowered{src: path, virt: virtualPath(path), pm: pm, fresh: true}
	p.files[path] = lw
	p.pruneLocked(map[string]bool{path: true})
	p.virt[lw.virt] = &virtDoc{lw: lw, version: 7}
	virtURI := lw.virtURI()
	if got := p.docPath(virtURI); got != "" {
		t.Errorf("docPath(%q) = %q; want rejected outside roots", virtURI, got)
	}
	p.serverDiagnostics(revisionNotification(virtURI, 7, "fresh"))
	if out := revisionOutput(t, p); len(out) != 0 {
		t.Errorf("outside-root diagnostics published before open: %+v", out)
	}
	if sd, stored := p.srvDiags[virtURI]; !stored || !sd.hasVer || sd.version != 7 {
		t.Errorf("diagnostics not stored under virt URI %q: %v", virtURI, p.srvDiags)
	}
	p.serverDiagnostics(revisionNotification(virtURI, 6, "old"))
	p.publishAll()
	if out := revisionOutput(t, p); len(out) != 0 {
		t.Errorf("stale outside-root diagnostics published: %+v", out)
	}
	if sd, stored := p.srvDiags[virtURI]; !stored || !sd.hasVer || sd.version != 7 {
		t.Errorf("stale diagnostics displaced stored v7 diagnostics: %v", p.srvDiags)
	}
	uri := pathURI(path)
	p.st.setDoc(uri, path, 1, newText([]byte(aLgo)))
	p.publishAll()
	out := revisionOutput(t, p)
	if len(out) != 1 || out[0].URI != uri || len(out[0].Diagnostics) != 1 || out[0].Diagnostics[0].Message != "fresh" {
		t.Errorf("after open, publications = %+v; want one fresh diagnostic on %s", out, uri)
	}
}

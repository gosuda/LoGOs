// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"slices"
	"strings"
	"testing"
)

func TestReversedRangeChangeIsNoop(t *testing.T) {
	f := newFixture(t, map[string]string{"p/p.go": "package p\n"}, fixtureOptions{})
	pURI := f.uri("p/p.go")
	f.open("p/p.go", 1)
	f.client.notify("textDocument/didChange", map[string]any{
		"textDocument": map[string]any{"uri": pURI, "version": 2},
		"contentChanges": []any{map[string]any{
			"range": map[string]any{
				"start": map[string]any{"line": 0, "character": 9},
				"end":   map[string]any{"line": 0, "character": 1},
			},
			"text": "INJECTED",
		}},
	})
	f.client.call("textDocument/hover", positionParams(pURI, Position{}))
	last := f.comp.bufferCalls()[len(f.comp.bufferCalls())-1]
	for path, text := range last {
		if strings.HasSuffix(path, "p.go") && string(text) != "package p\n" {
			t.Fatalf("a reversed range rewrote the document to %q", text)
		}
	}
}

const atomicRangeOrig = "a\U0001F600b\r\ncd\r\n"

func atomicRangeStore(t *testing.T, orig string) (*store, string) {
	t.Helper()
	const path = "/w/p.go"
	var st store
	st.init()
	st.setDoc("file:///w/p.go", path, 1, newText([]byte(orig)))
	return &st, path
}

func storeSnapshot(st *store, path string) (string, int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	doc := st.docs[path]
	if doc == nil {
		return "", -1
	}
	return string(doc.text.data), doc.version
}

func wantStoreState(t *testing.T, st *store, path, wantText string, wantVersion int) {
	t.Helper()
	if text, version := storeSnapshot(st, path); text != wantText || version != wantVersion {
		t.Errorf("store text = %q, version = %d, want %q, version %d", text, version, wantText, wantVersion)
	}
}

func rangeChange(startLine, startChar, endLine, endChar int, text string) contentChange {
	return contentChange{
		Range: &Range{
			Start: Position{Line: startLine, Character: startChar},
			End:   Position{Line: endLine, Character: endChar},
		},
		Text: text,
	}
}

func atomicValidChanges() []contentChange {
	return []contentChange{
		rangeChange(0, 1, 0, 3, "Z"),
		rangeChange(1, 0, 1, 2, "EF"),
	}
}

func atomicInvertedChanges() []contentChange {
	return []contentChange{
		rangeChange(0, 1, 0, 3, "Z"),
		rangeChange(1, 2, 1, 0, "BAD"),
		rangeChange(1, 0, 1, 2, "EF"),
	}
}

func TestStoreChangeRejectsInvertedSecondRangeAtomically(t *testing.T) {
	st, path := atomicRangeStore(t, atomicRangeOrig)

	if st.change(path, 2, atomicInvertedChanges()) {
		t.Errorf("change with an inverted second range was accepted, want rejection")
	}
	wantStoreState(t, st, path, atomicRangeOrig, 1)

	if !st.change(path, 2, atomicValidChanges()) {
		t.Errorf("valid retry at the rejected version 2 was refused, want acceptance against the original")
	}
	wantStoreState(t, st, path, "aZb\r\nEF\r\n", 2)
}

func TestRejectedGoChangesNotForwarded(t *testing.T) {
	f := newFixture(t, map[string]string{"p/p.go": atomicRangeOrig}, fixtureOptions{})
	pURI := f.uri("p/p.go")
	pPath := f.path("p/p.go")
	f.open("p/p.go", 1)

	sendChange := func(version int, changes []contentChange) {
		f.client.notify("textDocument/didChange", map[string]any{
			"textDocument":   map[string]any{"uri": pURI, "version": version},
			"contentChanges": changes,
		})
	}
	forwardedVersions := func() []int {
		var versions []int
		for _, m := range f.receivedMethod("textDocument/didChange") {
			td, _ := m["textDocument"].(map[string]any)
			uri, _ := td["uri"].(string)
			if uri != pURI {
				continue
			}
			v, _ := number(td["version"])
			versions = append(versions, v)
		}
		return versions
	}
	bufferText := func() (string, bool) {
		calls := f.comp.bufferCalls()
		if len(calls) == 0 {
			return "", false
		}
		text, ok := calls[len(calls)-1][pPath]
		return string(text), ok
	}
	barrier := func() {
		f.client.call("textDocument/hover", positionParams(pURI, Position{}))
	}

	sendChange(2, atomicInvertedChanges())
	sendChange(2, []contentChange{rangeChange(3, 0, 3, 0, "!")})
	sendChange(2, []contentChange{rangeChange(0, 1, 0, 3, "Z"), rangeChange(0, 3, 0, 4, "!")})
	barrier()
	if got := forwardedVersions(); len(got) != 0 {
		t.Errorf("rejected batch forwarded didChange versions %v to gopls, want none", got)
	}
	if text, ok := bufferText(); !ok {
		t.Errorf("no p.go buffer recorded after the rejected batch")
	} else if text != atomicRangeOrig {
		t.Errorf("rejected batch partially applied: buffer = %q, want untouched original %q", text, atomicRangeOrig)
	}

	sendChange(2, atomicValidChanges())
	barrier()
	if got := forwardedVersions(); !slices.Equal(got, []int{2}) {
		t.Errorf("after retry gopls saw didChange versions %v, want [2]", got)
	}
	if text, ok := bufferText(); !ok {
		t.Errorf("no p.go buffer recorded after the retry")
	} else if text != "aZb\r\nEF\r\n" {
		t.Errorf("after retry: buffer = %q, want %q", text, "aZb\r\nEF\r\n")
	}
}

func TestStoreChangeRejectsClampedInvertedRange(t *testing.T) {
	st, path := atomicRangeStore(t, atomicRangeOrig)

	changes := []contentChange{
		rangeChange(0, 999, 0, 500, "!"),
	}
	if st.change(path, 2, changes) {
		t.Errorf("inverted range clamping to a point was accepted, want rejection before clamping")
	}
	wantStoreState(t, st, path, atomicRangeOrig, 1)
}

func TestStoreChangeRejectsInvalidPositions(t *testing.T) {
	batches := [][]contentChange{
		{rangeChange(0, 500, 0, 999, "!")},
		{rangeChange(-1, 0, -1, 0, "!")},
		{rangeChange(0, -1, 0, -1, "!")},
		{rangeChange(3, 0, 3, 0, "!")},
		{rangeChange(0, 2, 0, 3, "!")},
		{rangeChange(0, 1, 0, 2, "!")},
		{rangeChange(1, 3, 1, 3, "!")},
		{
			rangeChange(0, 1, 0, 3, "Z"),
			rangeChange(0, 3, 0, 4, "!"),
		},
	}
	for _, changes := range batches {
		st, path := atomicRangeStore(t, atomicRangeOrig)
		if st.change(path, 2, changes) {
			t.Errorf("change with invalid batch %v was accepted, want rejection", changes)
		}
		wantStoreState(t, st, path, atomicRangeOrig, 1)
	}
}

func TestStoreChangeOrderedMultiEditAccepted(t *testing.T) {
	st, path := atomicRangeStore(t, "a\U0001F600b\r\ncd\r\nef\r\n")

	changes := []contentChange{
		rangeChange(0, 1, 0, 3, "Z"),
		rangeChange(1, 0, 1, 2, "CD"),
		rangeChange(2, 0, 2, 1, "E"),
	}
	if !st.change(path, 2, changes) {
		t.Errorf("ordered valid multi-edit batch was rejected, want acceptance")
	}
	wantStoreState(t, st, path, "aZb\r\nCD\r\nEf\r\n", 2)
}

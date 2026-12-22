// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"strings"
	"testing"
)

func TestOversizedSiblingCloseRevivesDocument(t *testing.T) {
	f := newFixture(t, map[string]string{"a/a.lgo": aLgo}, fixtureOptions{})
	virtURI := f.virtURI("a/a.lgo")
	loweredOpens := func() int {
		n := 0
		for _, p := range f.receivedMethod("textDocument/didOpen") {
			td, _ := p["textDocument"].(map[string]any)
			if td["uri"] != virtURI {
				continue
			}
			if text, _ := td["text"].(string); strings.Contains(text, "os.ReadFile(path)") {
				n++
			}
		}
		return n
	}

	f.open("a/a.lgo", 1)
	f.sync()
	if got := loweredOpens(); got != 1 {
		t.Fatalf("gopls got %d lowered opens, want the one establishing the virtual document", got)
	}

	f.client.notify("textDocument/didOpen", didOpenParams{TextDocument: textDocumentItem{
		URI: virtURI, LanguageID: "go", Version: 1, Text: strings.Repeat("x", maxDocBytes+1),
	}})
	f.sync()
	if got := loweredOpens(); got != 1 {
		t.Fatalf("oversized in-root sibling got %d lowered opens, want suppression at 1", got)
	}

	f.client.notify("textDocument/didClose", docParams{TextDocument: docIdentifier{URI: virtURI}})
	operand := shift(findPos(t, aLgo, "ReadFile(path)?", 0), len("ReadFile("))
	f.client.call("textDocument/hover", positionParams(f.uri("a/a.lgo"), operand))
	f.sync()
	if got := loweredOpens(); got != 2 {
		t.Errorf("closing the oversized sibling restored %d lowered opens, want 2 without a watched-files notification", got)
	}
	hovers := f.receivedMethod("textDocument/hover")
	if len(hovers) != 1 {
		t.Errorf("gopls got %d hovers after the oversized sibling closed, want the restored document to serve 1", len(hovers))
	} else if td, _ := hovers[0]["textDocument"].(map[string]any); td["uri"] != virtURI {
		t.Errorf("hover after close reached %v, want %s", td["uri"], virtURI)
	}
}

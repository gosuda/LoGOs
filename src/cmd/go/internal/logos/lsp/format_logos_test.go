// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"internal/testenv"
	"strings"
	"testing"
)

func applyTestTextEdits(t *testing.T, src string, edits []textEdit) string {
	t.Helper()
	changes := make([]contentChange, 0, len(edits))
	for i := len(edits) - 1; i >= 0; i-- {
		r := edits[i].Range
		changes = append(changes, contentChange{Range: &r, Text: edits[i].NewText})
	}
	out, ok := applyChanges(newText([]byte(src)), changes)
	if !ok || out == nil {
		t.Fatalf("applying text edits %+v failed", edits)
	}
	return string(out.data)
}

func TestProxyFormatsAndRangeFormatsLogosDocuments(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	tc := newToolchain(testenv.GoToolPath(t))

	const messy = `package a

import "os"

// Keep comment on First.
func First(p string?) (string, error) {
x:=p??"default.txt"
data:=os.ReadFile(x)?
return $"loaded {len(data)}",nil
}

func Second(a,b int) int {
return (a+b)*3
}
`

	f := newFixture(t, map[string]string{
		"a/a.lgo": messy,
	}, fixtureOptions{
		Tune: func(_ *fixture, o *Options) {
			o.Format = tc.Format
		},
	})
	f.open("a/a.lgo", 1)

	t.Run("rangeFormatting formats only selected lines", func(t *testing.T) {
		res := f.client.call("textDocument/rangeFormatting", map[string]any{
			"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
			"range": Range{
				Start: Position{Line: 11, Character: 0},
				End:   Position{Line: 14, Character: 0},
			},
			"options": map[string]any{"tabSize": 8, "insertSpaces": false},
		})
		var edits []textEdit
		if err := json.Unmarshal(res, &edits); err != nil {
			t.Fatalf("unmarshaling rangeFormatting edits: %v (%s)", err, res)
		}
		if len(edits) == 0 {
			t.Fatal("rangeFormatting returned no edits")
		}
		updated := applyTestTextEdits(t, messy, edits)
		if !strings.Contains(updated, "x:=p??\"default.txt\"") {
			t.Errorf("rangeFormatting modified unselected First function:\n%s", updated)
		}
		if !strings.Contains(updated, "func Second(a, b int) int {\n\treturn (a + b) * 3\n}") {
			t.Errorf("rangeFormatting did not format selected Second function:\n%s", updated)
		}
		if reqs := f.receivedMethod("textDocument/rangeFormatting"); len(reqs) != 0 {
			t.Errorf("gopls received %d rangeFormatting requests for .lgo, want 0", len(reqs))
		}
	})

	t.Run("full formatting formats whole document and second pass returns empty edits", func(t *testing.T) {
		res := f.client.call("textDocument/formatting", map[string]any{
			"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
			"options":      map[string]any{"tabSize": 8, "insertSpaces": false},
		})
		var edits []textEdit
		if err := json.Unmarshal(res, &edits); err != nil {
			t.Fatalf("unmarshaling formatting edits: %v (%s)", err, res)
		}
		if len(edits) == 0 {
			t.Fatal("formatting returned no edits on unformatted .lgo")
		}
		formatted := applyTestTextEdits(t, messy, edits)
		for _, want := range []string{
			"// Keep comment on First.\nfunc First(p string?) (string, error) {\n",
			"\tx := p ?? \"default.txt\"\n",
			"\tdata := os.ReadFile(x)?\n",
			"\treturn $\"loaded {len(data)}\", nil\n",
			"func Second(a, b int) int {\n\treturn (a + b) * 3\n}\n",
		} {
			if !strings.Contains(formatted, want) {
				t.Errorf("formatted document missing %q:\n%s", want, formatted)
			}
		}

		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: f.uri("a/a.lgo"), Version: 2},
			ContentChanges: []contentChange{{Text: formatted}},
		})
		again := f.client.call("textDocument/formatting", map[string]any{
			"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
			"options":      map[string]any{"tabSize": 8, "insertSpaces": false},
		})
		if string(again) != "[]" {
			t.Errorf("formatting already-formatted .lgo = %s, want []", again)
		}
	})

	t.Run("crlf preservation and syntax error failure", func(t *testing.T) {
		crlfSrc := "package a\r\n\r\nfunc F() int {\r\nreturn 1+2\r\n}\r\n"
		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: f.uri("a/a.lgo"), Version: 3},
			ContentChanges: []contentChange{{Text: crlfSrc}},
		})
		res := f.client.call("textDocument/formatting", map[string]any{
			"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
			"options":      map[string]any{"tabSize": 8, "insertSpaces": false},
		})
		var edits []textEdit
		if err := json.Unmarshal(res, &edits); err != nil {
			t.Fatalf("unmarshaling CRLF edits: %v", err)
		}
		got := applyTestTextEdits(t, crlfSrc, edits)
		want := "package a\r\n\r\nfunc F() int {\r\n\treturn 1 + 2\r\n}\r\n"
		if got != want {
			t.Errorf("CRLF formatting = %q, want %q", got, want)
		}

		f.client.notify("textDocument/didChange", didChangeParams{
			TextDocument:   versionedID{URI: f.uri("a/a.lgo"), Version: 4},
			ContentChanges: []contentChange{{Text: "package a\nfunc broken( {\n"}},
		})
		msg := f.client.callMessage("textDocument/formatting", map[string]any{
			"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
			"options":      map[string]any{"tabSize": 8, "insertSpaces": false},
		})
		if len(msg.Error) == 0 {
			t.Fatalf("formatting broken .lgo succeeded with %s, want error", msg.Result)
		}
	})
}

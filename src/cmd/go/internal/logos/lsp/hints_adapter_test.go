// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cmd/go/internal/logos/hints"
)

const wiringLgo = `package a

type User struct{ Name string }

func (u *User) Greet() string { return u.Name }

func name(u *User?) string {
	if u != nil {
		return u.Greet()
	}
	return ""
}

func get() (int, error) { return 1, nil }

func run() error {
	n := get()?
	_ = n
	return nil
}
`

type fixDiag struct {
	Schema, File             string
	Start                    Position
	Len                      int
	Description, Replacement string
}

func autofixLine(t *testing.T, d fixDiag) json.RawMessage {
	t.Helper()
	end := shift(d.Start, d.Len)
	return toJSON(t, map[string]any{
		"schema_version": d.Schema,
		"severity":       "deny",
		"rule_id":        "correctness::nil_deref_unproven",
		"file":           d.File,
		"span": map[string]int{
			"start_line": d.Start.Line + 1, "start_col": d.Start.Character + 1,
			"end_line": end.Line + 1, "end_col": end.Character + 1,
		},
		"message": "possible nil dereference of u",
		"autofix_candidates": []any{map[string]any{
			"description": d.Description,
			"replacement": d.Replacement,
		}},
	})
}

func TestProxyHintsEndToEnd(t *testing.T) {
	goplsAction := map[string]any{"title": "from gopls", "command": "gopls.test", "arguments": []any{"argument"}}
	const guideTitle = "use optional chaining with a ?? default"
	const guideReplacement = `(u?.Greet() ?? "")`
	narrowed := shift(findPos(t, wiringLgo, "u.Greet", 0), len("u.Greet"))
	q := findPos(t, wiringLgo, "get()?", 0)
	site := span(q, len("get()?"))
	lowered := "n, _e := get()\n_logosTrace(_e)\nif _e != nil { return \"\", _e }"
	report := toJSON(t, map[string]any{
		"schemaVersion": "1.0",
		"package":       "example.com/w/a",
		"files": []any{map[string]any{
			"file": "a.lgo",
			"narrowed": []any{map[string]any{
				"position": map[string]any{"line": narrowed.Line, "character": narrowed.Character},
				"name":     "u",
				"type":     "*User",
			}},
			"unions": []any{},
			"sites": []any{map[string]any{
				"range": map[string]any{
					"start": map[string]any{"line": site.Start.Line, "character": site.Start.Character},
					"end":   map[string]any{"line": site.End.Line, "character": site.End.Character},
				},
				"kind":    "try",
				"lowered": lowered,
			}},
			"allocs": []any{},
		}},
	})
	f := newFixture(t, map[string]string{"a/a.lgo": wiringLgo}, fixtureOptions{
		Script: func(string) fakeScript {
			return fakeScript{Responses: map[string]json.RawMessage{
				"textDocument/inlayHint": toJSON(t, []any{}),
				"textDocument/hover": toJSON(t, map[string]any{
					"contents": map[string]any{"kind": "markdown", "value": "gopls hover"},
				}),
				"textDocument/codeAction": toJSON(t, []any{goplsAction}),
			}}
		},
		Tune: func(f *fixture, o *Options) {
			o.HintsJSON = func(context.Context, string, map[string][]byte) (json.RawMessage, error) {
				return report, nil
			}
			o.Hints = hints.Serve
			o.CodeActions = codeActionsAdapter
		},
	})
	aPath := f.path("a/a.lgo")
	greet := findPos(t, wiringLgo, "u.Greet()", 0)
	var diags []Diagnostic
	for _, line := range []json.RawMessage{
		autofixLine(t, fixDiag{Schema: "2.0", File: aPath, Start: greet, Len: len("u.Greet()"), Description: "from another schema", Replacement: "x"}),
		autofixLine(t, fixDiag{Schema: "1.0", File: aPath, Start: greet, Len: len("u.Greet()"), Description: guideTitle, Replacement: guideReplacement}),
		autofixLine(t, fixDiag{Schema: "1.0", File: f.path("a/other.lgo"), Start: greet, Len: len("u.Greet()"), Description: "from another file", Replacement: "x"}),
	} {
		d, ok := parseDiagnostic(line)
		if !ok {
			t.Fatalf("parseDiagnostic rejected %s", line)
		}
		diags = append(diags, d)
	}
	f.comp.setDiagnostics(filepath.Dir(aPath), diags...)
	f.open("a/a.lgo", 1)

	inlay := f.client.call("textDocument/inlayHint", map[string]any{
		"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
		"range": map[string]any{
			"start": map[string]any{"line": 0, "character": 0},
			"end":   map[string]any{"line": 1000, "character": 0},
		},
	})
	if !strings.Contains(string(inlay), "narrowed:") || !strings.Contains(string(inlay), "*User") {
		t.Errorf("inlayHint lacks the narrowed hint: %s", inlay)
	}

	hover := f.client.call("textDocument/hover", map[string]any{
		"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
		"position":     q,
	})
	var hoverBody struct {
		Contents struct {
			Value string `json:"value"`
		} `json:"contents"`
	}
	if err := json.Unmarshal(hover, &hoverBody); err != nil {
		t.Fatalf("hover response is not JSON: %v\n%s", err, hover)
	}
	if !strings.Contains(hoverBody.Contents.Value, lowered) {
		t.Errorf("hover lacks the reported lowered code %q:\n%s", lowered, hoverBody.Contents.Value)
	}
	if !strings.Contains(hoverBody.Contents.Value, "gopls hover") {
		t.Errorf("hover lost the gopls text: %s", hoverBody.Contents.Value)
	}

	actions := f.client.call("textDocument/codeAction", map[string]any{
		"textDocument": map[string]any{"uri": f.uri("a/a.lgo")},
		"range":        span(greet, len("u.Greet()")),
		"context":      map[string]any{"diagnostics": []any{}},
	})
	var received []json.RawMessage
	if err := json.Unmarshal(actions, &received); err != nil || len(received) != 2 {
		t.Fatalf("want the gopls action and guidance for one current LoGOs diagnostic, got %s (err: %v)", actions, err)
	}
	sameJSON(t, "gopls action", received[0], goplsAction)
	var guide struct {
		Title       string                `json:"title"`
		Diagnostics []hints.LSPDiagnostic `json:"diagnostics"`
		Disabled    json.RawMessage       `json:"disabled"`
		Edit        json.RawMessage       `json:"edit"`
		Command     json.RawMessage       `json:"command"`
		Data        json.RawMessage       `json:"data"`
	}
	if err := json.Unmarshal(received[1], &guide); err != nil {
		t.Fatal(err)
	}
	if guide.Disabled != nil || guide.Command != nil || guide.Data != nil || guide.Title != guideTitle+" (review before applying)" {
		t.Errorf("want enabled quick fix with review warning: %s", received[1])
	}
	sameJSON(t, "quick fix edit", guide.Edit, map[string]any{"changes": map[string]any{f.uri("a/a.lgo"): []any{map[string]any{"range": span(greet, len("u.Greet()")), "newText": guideReplacement}}}})
	if len(guide.Diagnostics) != 1 || guide.Diagnostics[0].Code != "correctness::nil_deref_unproven" {
		t.Errorf("guidance lost its diagnostic: %s", received[1])
	}
}

const adapterSrc = "package p\n\nfunc name(u *User?) string {\n\treturn u.Name\n}\n"

func nameSpan(t *testing.T) (Position, json.RawMessage) {
	t.Helper()
	off := strings.Index(adapterSrc, "u.Name")
	start := newText([]byte(adapterSrc)).position(off)
	return start, toJSON(t, span(start, len("u.Name")))
}

func TestCodeActionsAdapterSkipsBadLines(t *testing.T) {
	start, rng := nameSpan(t)
	line := func(schema, description string) []byte {
		return autofixLine(t, fixDiag{Schema: schema, File: "/w/fixes.lgo", Start: start, Len: len("u.Name"), Description: description, Replacement: "x"})
	}
	lines := [][]byte{
		[]byte("go: finding module for package"),
		line("1.0", "first fix"),
		line("2.0", "another schema"),
		[]byte(`{"schema_version":"1.0","span":"not a span"}`),
		line("1.0", "second fix"),
		nil,
	}
	actions, err := codeActionsAdapter(lines, []byte(adapterSrc), rng)
	if err != nil {
		t.Fatalf("a bad diagnostic line made the adapter fail: %v", err)
	}
	got := make([]string, 0, len(actions))
	for _, action := range actions {
		got = append(got, action.Title)
	}
	if want := []string{"first fix (review before applying)", "second fix (review before applying)"}; !slices.Equal(got, want) {
		t.Errorf("titles = %q, want %q", got, want)
	}
}

func TestCodeActionsAdapterEdits(t *testing.T) {
	const src = "package p\nfunc name(u *User?) string {\n\tlog()\n\treturn \"𝄞\" + u.Name\n}\n"
	const diag = `{"schema_version":"1.0","severity":"deny","rule_id":"correctness::nil_deref_unproven","file":"/w/user #1.lgo","message":"possible nil dereference of u","span":{"start_line":4,"start_col":18,"end_line":4,"end_col":24},"autofix_candidates":[{"description":"use a default","replacement":"(u?.Name ?? \"\")"},{"description":"guard u","insert_before_line":3,"replacement":"\tif u == nil { return \"\" }\n"}]}`
	actions, err := codeActionsAdapter([][]byte{[]byte(diag)}, []byte(src), toJSON(t, span(Position{Line: 3, Character: 15}, 6)))
	if err != nil {
		t.Fatal(err)
	}
	want := []hints.TextEdit{
		{Range: hints.Range{Start: hints.Position{Line: 3, Character: 15}, End: hints.Position{Line: 3, Character: 21}}, NewText: `(u?.Name ?? "")`},
		{Range: hints.Range{Start: hints.Position{Line: 2}, End: hints.Position{Line: 2}}, NewText: "\tif u == nil { return \"\" }\n"},
	}
	if len(actions) != len(want) {
		t.Fatalf("want replacement and insertion, got %+v", actions)
	}
	const uri = "file:///w/user%20%231.lgo"
	for i, action := range actions {
		changes := action.Edit.Changes
		if edits := changes[uri]; len(changes) != 1 || len(edits) != 1 || edits[0] != want[i] {
			t.Errorf("action %d changes = %+v, want %s: %+v", i, changes, uri, want[i])
		}
	}
}

func TestCodeActionsAdapterNoGuidance(t *testing.T) {
	start, rng := nameSpan(t)
	good := autofixLine(t, fixDiag{Schema: "1.0", File: "/w/fixes.lgo", Start: start, Len: len("u.Name"), Description: "fix", Replacement: "x"})
	elsewhere := toJSON(t, Range{Start: Position{Line: 0, Character: 0}, End: Position{Line: 0, Character: 3}})
	for _, tc := range []struct {
		name  string
		diags [][]byte
		rng   json.RawMessage
	}{
		{"no diagnostics", nil, rng},
		{"only unreadable lines", [][]byte{[]byte("not json"), toJSON(t, map[string]any{"schema_version": "2.0"})}, rng},
		{"range off the diagnostic", [][]byte{good}, elsewhere},
	} {
		actions, err := codeActionsAdapter(tc.diags, []byte(adapterSrc), tc.rng)
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if len(actions) != 0 {
			t.Errorf("%s: adapter result = %+v, want no guidance", tc.name, actions)
		}
	}
}

func TestCodeActionsAdapterRejectsBadRange(t *testing.T) {
	if actions, err := codeActionsAdapter(nil, []byte(adapterSrc), json.RawMessage(`{"start":"here"}`)); err == nil {
		t.Errorf("adapter result = %+v, want an error for an unreadable range", actions)
	}
}

func TestCodeActionsOverlayDiagUsesOriginalFileURI(t *testing.T) {
	start, rng := nameSpan(t)
	const replacement = `u?.Name ?? ""`
	wantRange := span(start, len("u.Name"))

	orig := filepath.Join(t.TempDir(), "a.lgo")
	if err := os.WriteFile(orig, []byte(adapterSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	ov, err := newOverlay(map[string][]byte{orig: []byte(adapterSrc)})
	if err != nil {
		t.Fatal(err)
	}
	var backing string
	for back, original := range ov.back {
		if original == orig {
			backing = back
			break
		}
	}
	if backing == "" {
		t.Fatalf("overlay %v has no backing file for %q", ov.back, orig)
	}
	if _, err := os.Stat(backing); err != nil {
		t.Fatalf("backing file %q: %v", backing, err)
	}

	checkActions := func(raw []byte) {
		actions, err := codeActionsAdapter([][]byte{raw}, []byte(adapterSrc), rng)
		if err != nil {
			t.Fatalf("codeActionsAdapter: %v", err)
		}
		if len(actions) != 1 {
			t.Fatalf("codeActionsAdapter actions = %+v, want exactly one action", actions)
		}
		changes := actions[0].Edit.Changes
		if len(changes) != 1 {
			t.Fatalf("action Edit.Changes = %+v, want exactly one key", changes)
		}
		edits, ok := changes[pathURI(orig)]
		if !ok {
			t.Fatalf("action Edit.Changes = %+v, want key %q", changes, pathURI(orig))
		}
		if len(edits) != 1 {
			t.Fatalf("action edits for %q = %+v, want exactly one edit", pathURI(orig), edits)
		}
		expectedRange := hints.Range{Start: hints.Position{Line: wantRange.Start.Line, Character: wantRange.Start.Character}, End: hints.Position{Line: wantRange.End.Line, Character: wantRange.End.Character}}
		if edits[0].Range != expectedRange {
			t.Errorf("edit range = %+v, want %+v", edits[0].Range, expectedRange)
		}
		if edits[0].NewText != replacement {
			t.Errorf("edit newText = %q, want %q", edits[0].NewText, replacement)
		}
	}

	line := autofixLine(t, fixDiag{Schema: "1.0", File: backing, Start: start, Len: len("u.Name"), Description: "fix", Replacement: replacement})
	ds := parseCompiledDiags([]byte(line), ov, nil)[filepath.Dir(orig)]
	if len(ds) != 1 {
		t.Fatalf("parseCompiledDiags(backing diagnostic) keyed by %q = %+v, want exactly one diagnostic", filepath.Dir(orig), ds)
	}
	if ds[0].File != orig {
		t.Fatalf("parseCompiledDiags(backing diagnostic).File = %q, want original file %q", ds[0].File, orig)
	}

	if err := ov.release(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backing); !os.IsNotExist(err) {
		t.Fatalf("backing file %q still exists after release (stat err = %v)", backing, err)
	}
	checkActions(ds[0].Raw)

	// Control: a diagnostic already naming the original file must produce
	// the same single original URI through the same released overlay.
	line = autofixLine(t, fixDiag{Schema: "1.0", File: orig, Start: start, Len: len("u.Name"), Description: "fix", Replacement: replacement})
	ds = parseCompiledDiags([]byte(line), ov, nil)[filepath.Dir(orig)]
	if len(ds) != 1 {
		t.Fatalf("parseCompiledDiags(original diagnostic) keyed by %q = %+v, want exactly one diagnostic", filepath.Dir(orig), ds)
	}
	if ds[0].File != orig {
		t.Fatalf("parseCompiledDiags(original diagnostic).File = %q, want original file %q", ds[0].File, orig)
	}
	checkActions(ds[0].Raw)
}

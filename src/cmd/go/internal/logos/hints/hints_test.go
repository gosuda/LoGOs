// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"bytes"
	"encoding/json"
	"go/parser"
	"go/token"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestMain(m *testing.M) {
	testenv.RunWithTempGOPATH(m)
}

type fixture struct {
	path string
	src  []byte
}

func compilerFixture(t *testing.T, name string) fixture {
	t.Helper()
	path := filepath.Join(testenv.GOROOT(t), "src", "cmd", "compile", "internal", "logos", "testdata", "hints", name)
	return loadFixture(t, path)
}

func localFixture(t *testing.T, name string) fixture {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return loadFixture(t, path)
}

func loadFixture(t *testing.T, path string) fixture {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{path: path, src: src}
}

func importConfig(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), testenv.GoToolPath(t), "list", "-export", "-deps",
		"-f", "{{if .Export}}packagefile {{.ImportPath}}={{.Export}}{{end}}", "logos/rt", "strconv", "sync/atomic")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list -export: %v", err)
	}
	path := filepath.Join(dir, "importcfg")
	if err := os.WriteFile(path, out, 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

func compile(t *testing.T, f fixture, flags ...string) []byte {
	t.Helper()
	testenv.MustHaveGoBuild(t)
	dir := t.TempDir()
	args := []string{"tool", "compile", "-p", "p", "-importcfg", importConfig(t, dir), "-o", filepath.Join(dir, "o.a")}
	args = append(append(args, flags...), f.path)
	cmd := exec.CommandContext(t.Context(), testenv.GoToolPath(t), args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			t.Fatal(err)
		}
	}
	return out.Bytes()
}

func compileHints(t *testing.T, f fixture) (*Report, json.RawMessage) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "hints.json")
	if msg := compile(t, f, "-logos.mode=hints", "-logos.hintsout="+out); len(msg) != 0 {
		t.Fatalf("hints compile printed %q", msg)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("hints compile wrote no report: %v", err)
	}
	r, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	return r, data
}

func positionAt(src []byte, off int) Position {
	before := string(src[:off])
	text := before[strings.LastIndex(before, "\n")+1:]
	return Position{Line: strings.Count(before, "\n"), Character: len(utf16.Encode([]rune(text)))}
}

func startOf(t *testing.T, src []byte, needle string) Position {
	t.Helper()
	i := bytes.Index(src, []byte(needle))
	if i < 0 {
		t.Fatalf("fixture lacks %q", needle)
	}
	return positionAt(src, i)
}

func endOf(t *testing.T, src []byte, needle string) Position {
	t.Helper()
	i := bytes.Index(src, []byte(needle))
	if i < 0 {
		t.Fatalf("fixture lacks %q", needle)
	}
	return positionAt(src, i+len(needle))
}

var wholeFile = Range{End: Position{Line: 1 << 20}}

func labelsAt(hs []InlayHint, pos Position) []string {
	var out []string
	for _, h := range hs {
		if h.Position == pos {
			out = append(out, h.Label)
		}
	}
	return out
}

func TestInlayNarrowedAndUnion(t *testing.T) {
	f := compilerFixture(t, "sites.lgo")
	r, _ := compileHints(t, f)
	hs := InlayHints(r, f.path, wholeFile)
	for _, c := range []struct {
		pos   Position
		label string
	}{
		{endOf(t, f.src, "\t\treturn u"), "/* narrowed: *User */"},
		{endOf(t, f.src, "\t\treturn \"é😀\" + u"), "/* narrowed: *User */"},
		{endOf(t, f.src, "switch s"), "/* union: Circle | Square */"},
	} {
		if got := labelsAt(hs, c.pos); !slices.Contains(got, c.label) {
			t.Errorf("hints at %+v: %q, want %q", c.pos, got, c.label)
		}
	}
	for _, h := range hs {
		if strings.HasPrefix(h.Label, "/* narrowed") && h.Position.Line == startOf(t, f.src, "if u != nil").Line {
			t.Errorf("the nil test itself carries %q", h.Label)
		}
	}
}

func TestInlayAllocationBadges(t *testing.T) {
	lgo := compilerFixture(t, "sites.lgo")
	r, _ := compileHints(t, lgo)
	hs := InlayHints(r, lgo.path, wholeFile)
	for _, c := range []struct{ needle, badge string }{
		{`&User{Name: "kept"}`, "[heap]"},
		{`&User{Name: "tmp"}`, "[stack]"},
		{"primes", "[rodata]"},
	} {
		if got := labelsAt(hs, startOf(t, lgo.src, c.needle)); !slices.Contains(got, c.badge) {
			t.Errorf("%s: hints %q, want %s", c.needle, got, c.badge)
		}
	}
	goFile := compilerFixture(t, "alloc.go")
	gr, _ := compileHints(t, goFile)
	ghs := InlayHints(gr, goFile.path, wholeFile)
	for _, c := range []struct{ needle, badge string }{
		{"&T{1, 2}", "[heap]"},
		{"&T{3, 4}", "[stack]"},
	} {
		if got := labelsAt(ghs, startOf(t, goFile.src, c.needle)); !slices.Contains(got, c.badge) {
			t.Errorf("Go file %s: hints %q, want %s", c.needle, got, c.badge)
		}
	}
}

func TestInlayArenaBadgeGoPackage(t *testing.T) {
	t.Setenv("GOEXPERIMENT", "logosarena")
	goFile := compilerFixture(t, "alloc.go")
	r, _ := compileHints(t, goFile)
	hs := InlayHints(r, goFile.path, wholeFile)
	if got := labelsAt(hs, endOf(t, goFile.src, "buf := make")); !slices.Contains(got, "[arena]") {
		t.Errorf("Go file buf := make: hints %q, want [arena]", got)
	}
}

func TestInlayArenaBadge(t *testing.T) {
	r := &Report{Files: []File{{File: "a.lgo", Allocs: []Alloc{
		{Position: Position{Line: 3, Character: 4}, Tier: "arena", Message: "make([]byte, n) does not escape"},
	}}}}
	hs := InlayHints(r, "/w/a.lgo", wholeFile)
	if len(hs) != 1 || hs[0].Label != "[arena]" || hs[0].Tooltip != "make([]byte, n) does not escape" {
		t.Errorf("arena hint: %+v", hs)
	}
}

func TestInlayHonorsRange(t *testing.T) {
	f := compilerFixture(t, "sites.lgo")
	r, _ := compileHints(t, f)
	from := startOf(t, f.src, "func narrowed(")
	to := startOf(t, f.src, "func narrowedUnicode(")
	var narrowed []InlayHint
	for _, h := range InlayHints(r, f.path, Range{Start: from, End: to}) {
		if strings.HasPrefix(h.Label, "/* narrowed") {
			narrowed = append(narrowed, h)
		}
	}
	if len(narrowed) != 1 || narrowed[0].Position.Line >= to.Line || narrowed[0].Position.Line < from.Line {
		t.Errorf("narrowed hints in the narrowed function: %+v", narrowed)
	}
}

func TestInlayUnknownFile(t *testing.T) {
	f := compilerFixture(t, "sites.lgo")
	r, _ := compileHints(t, f)
	if hs := InlayHints(r, "/w/other.lgo", wholeFile); len(hs) != 0 {
		t.Errorf("hints for an unknown file: %+v", hs)
	}
}

func siteLowered(t *testing.T, r *Report, file, kind string, pos Position) string {
	t.Helper()
	for _, s := range r.file(file).Sites {
		if s.Kind == kind && s.Range.holds(pos) {
			return s.Lowered
		}
	}
	t.Fatalf("report has no %s site at %+v", kind, pos)
	return ""
}

func TestHoverLoweredSites(t *testing.T) {
	f := compilerFixture(t, "sites.lgo")
	r, _ := compileHints(t, f)
	for _, c := range []struct {
		name  string
		kind  string
		pos   Position
		title string
	}{
		{"try", SiteTry, startOf(t, f.src, "?\n\t_ = n"), "`?`"},
		{"const for", SiteConstFor, startOf(t, f.src, "const for"), "`const for`"},
		{"const switch", SiteConstSwitch, startOf(t, f.src, "const switch"), "`const switch`"},
		{"interpolation", SiteInterp, startOf(t, f.src, `$"user {name}!"`), "`$\"...\"`"},
	} {
		h := HoverAt(r, f.path, c.pos)
		if h == nil {
			t.Errorf("%s: no hover at %+v", c.name, c.pos)
			continue
		}
		if h.Contents.Kind != "markdown" || !strings.Contains(h.Contents.Value, c.title) {
			t.Errorf("%s: hover %+v lacks title %s", c.name, h.Contents, c.title)
		}
		if lowered := siteLowered(t, r, f.path, c.kind, c.pos); lowered == "" || !strings.Contains(h.Contents.Value, lowered) {
			t.Errorf("%s: hover does not show the reported lowered code %q:\n%s", c.name, lowered, h.Contents.Value)
		}
		hoverParsesAsGo(t, c.name, h.Contents.Value)
		if h.Range == nil || h.Range.Start.Line != c.pos.Line {
			t.Errorf("%s: hover range %+v", c.name, h.Range)
		}
	}
	if h := HoverAt(r, f.path, startOf(t, f.src, "func area")); h != nil {
		t.Errorf("hover outside any site: %+v", h)
	}
}

func hoverParsesAsGo(t *testing.T, name, value string) {
	t.Helper()
	_, after, ok := strings.Cut(value, "```go\n")
	if !ok {
		t.Errorf("%s: hover has no go code block:\n%s", name, value)
		return
	}
	block, _, ok := strings.Cut(after, "\n```")
	if !ok {
		t.Errorf("%s: hover code block does not close:\n%s", name, value)
		return
	}
	wrapped := "package p\nfunc _() {\n" + block + "\n}\n"
	if _, err := parser.ParseFile(token.NewFileSet(), "hover.go", wrapped, 0); err != nil {
		t.Errorf("%s: hover code does not parse as Go: %v:\n%s", name, err, block)
	}
}

func TestHoverFixedBytes(t *testing.T) {
	f := compilerFixture(t, "interp.lgo")
	r, _ := compileHints(t, f)
	for _, c := range []struct{ needle, fixed string }{
		{`$"user {name}: {n} items, {ratio}, {ok}, {raw}"`, "Fixed: 68B + dynamic"},
		{`$"{{id}}={n}"`, "Fixed: 25B + dynamic"},
		{`$"plain"`, "Fixed: 5B + dynamic"},
	} {
		h := HoverAt(r, f.path, startOf(t, f.src, c.needle))
		if h == nil || !strings.Contains(h.Contents.Value, c.fixed) {
			t.Errorf("%s: hover %+v, want %q", c.needle, h, c.fixed)
		}
	}
}

func TestHoverFixedBytesOnlyForInterpolation(t *testing.T) {
	f := compilerFixture(t, "sites.lgo")
	r, _ := compileHints(t, f)
	if h := HoverAt(r, f.path, startOf(t, f.src, `$"user {name}!"`)); h == nil || !strings.Contains(h.Contents.Value, "Fixed:") {
		t.Errorf("interpolation hover lacks fixed bytes: %+v", h)
	}
	for _, needle := range []string{"?\n\t_ = n", "const switch", "const for"} {
		h := HoverAt(r, f.path, startOf(t, f.src, needle))
		if h == nil || strings.Contains(h.Contents.Value, "Fixed:") {
			t.Errorf("hover at %q: %+v", needle, h)
		}
	}
}

func TestServe(t *testing.T) {
	f := compilerFixture(t, "sites.lgo")
	_, data := compileHints(t, f)
	uri := "file://" + filepath.ToSlash(f.path)
	inlay := mustJSON(t, map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"range":        wholeFile,
	})
	out, err := Serve("textDocument/inlayHint", inlay, data)
	if err != nil {
		t.Fatal(err)
	}
	var hs []InlayHint
	if err := json.Unmarshal(out, &hs); err != nil || len(hs) == 0 {
		t.Fatalf("inlayHint result %s: %v", out, err)
	}
	hover := mustJSON(t, map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     startOf(t, f.src, "const switch"),
	})
	out, err = Serve("textDocument/hover", hover, data)
	var h Hover
	if err != nil || json.Unmarshal(out, &h) != nil || !strings.Contains(h.Contents.Value, "switch") {
		t.Fatalf("hover result %s: %v", out, err)
	}
	miss := mustJSON(t, map[string]any{
		"textDocument": map[string]any{"uri": uri},
		"position":     startOf(t, f.src, "func area"),
	})
	if out, err := Serve("textDocument/hover", miss, data); err != nil || out != nil {
		t.Errorf("hover outside a site: %s, %v", out, err)
	}
	if _, err := Serve("textDocument/definition", hover, data); err == nil {
		t.Error("Serve accepted a method it does not own")
	}
	if _, err := Serve("textDocument/hover", hover, json.RawMessage(`{"schemaVersion":"9.9"}`)); err == nil {
		t.Error("Serve accepted a report of another schema version")
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func diagnostics(t *testing.T, f fixture) []Diagnostic {
	t.Helper()
	policy := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policy, []byte(`{"version":1}`), 0o666); err != nil {
		t.Fatal(err)
	}
	var out []Diagnostic
	for line := range bytes.SplitSeq(compile(t, f, "-logos.json", "-logos.cfg="+policy), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		d, err := DecodeDiagnostic(line)
		if err != nil {
			t.Fatalf("diagnostic line %q: %v", line, err)
		}
		out = append(out, d)
	}
	return out
}

func checkEdit(t *testing.T, a CodeAction, want TextEdit) {
	t.Helper()
	data, err := json.Marshal(a)
	if err != nil || bytes.Contains(data, []byte(`"disabled":`)) || len(a.Edit.Changes) != 1 {
		t.Fatalf("expected enabled single-file edit: %s (%v)", data, err)
	}
	for _, edits := range a.Edit.Changes {
		if len(edits) != 1 || edits[0] != want {
			t.Errorf("got edits %+v, want %+v", edits, want)
		}
	}
}

func TestCodeActionsSuggestOptionalHandling(t *testing.T) {
	f := localFixture(t, "fixes.lgo")
	diags := diagnostics(t, f)
	if len(diags) != 1 || len(diags[0].AutofixCandidates) != 2 {
		t.Fatalf("diagnostics %+v", diags)
	}
	line := Range{Start: startOf(t, f.src, "\treturn u.Name"), End: endOf(t, f.src, "\treturn u.Name")}
	actions := CodeActions(diags, f.src, line)
	want := map[string]TextEdit{"use optional chaining with a ?? default (review before applying)": {Range: Range{Start: startOf(t, f.src, "u.Name"), End: endOf(t, f.src, "u.Name")}, NewText: `(u?.Name ?? "")`}, "return early when u is nil (review before applying)": {Range: Range{Start: line.Start, End: line.Start}, NewText: "\tif u == nil {\n\t\treturn \"\"\n\t}\n"}}
	if len(actions) != len(want) {
		t.Fatalf("%d actions, want %d: %+v", len(actions), len(want), actions)
	}
	for _, a := range actions {
		preview, ok := want[a.Title]
		if !ok || a.Kind != "quickfix" || len(a.Diagnostics) != 1 || a.Diagnostics[0].Code != "correctness::nil_deref_unproven" {
			t.Errorf("action %+v", a)
			continue
		}
		checkEdit(t, a, preview)
		delete(want, a.Title)
	}
}

func TestCodeActionsSuggestErrorPropagation(t *testing.T) {
	f := localFixture(t, "discard.lgo")
	diags := diagnostics(t, f)
	cursor := startOf(t, f.src, "f()\n\treturn nil")
	actions := CodeActions(diags, f.src, Range{Start: cursor, End: cursor})
	if len(actions) != 1 || actions[0].Title != "add ? to propagate the error (review before applying)" {
		t.Fatalf("actions %+v", actions)
	}
	end := cursor
	end.Character += len("f()")
	checkEdit(t, actions[0], TextEdit{Range: Range{Start: cursor, End: end}, NewText: "f()?"})
}

func TestCodeActionsOutsideRange(t *testing.T) {
	f := localFixture(t, "discard.lgo")
	diags := diagnostics(t, f)
	top := Range{Start: Position{}, End: Position{Line: 1}}
	if actions := CodeActions(diags, f.src, top); len(actions) != 0 {
		t.Errorf("actions away from the diagnostic: %+v", actions)
	}
}

func TestCodeActionsUTF16(t *testing.T) {
	src := []byte("x := \"é😀\" + f()\n")
	at := bytes.Index(src, []byte("f()"))
	d := Diagnostic{
		File: "/w/utf16.lgo", SchemaVersion: "1.0", Severity: "deny", RuleID: "slop::discarded_error",
		Span:              Span{StartLine: 1, StartCol: at + 1, EndLine: 1, EndCol: at + 4},
		AutofixCandidates: []Fix{{Description: "add ? to propagate the error", Replacement: "f()?"}},
	}
	actions := CodeActions([]Diagnostic{d}, src, wholeFile)
	if len(actions) != 1 || len(actions[0].Diagnostics) != 1 {
		t.Fatalf("actions %+v", actions)
	}
	got := actions[0].Diagnostics[0].Range
	want := Range{Start: startOf(t, src, "f()"), End: endOf(t, src, "f()")}
	checkEdit(t, actions[0], TextEdit{Range: want, NewText: "f()?"})
	if got != want || want.Start.Character != 13 {
		t.Errorf("diagnostic range %+v, want %+v (character 13)", got, want)
	}
}

func TestCodeActionsSuppressRemappedAndAtomicEdits(t *testing.T) {
	writeFixture := func(t *testing.T, name, src string) fixture {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(src), 0o666); err != nil {
			t.Fatal(err)
		}
		return fixture{path: path, src: []byte(src)}
	}
	byRule := func(t *testing.T, diags []Diagnostic, rule string) []Diagnostic {
		t.Helper()
		var out []Diagnostic
		for _, d := range diags {
			if d.RuleID == rule {
				out = append(out, d)
			}
		}
		if len(out) != 1 {
			t.Fatalf("diagnostics with rule %q: %+v", rule, diags)
		}
		return out
	}

	// The `ok` finding precedes the directive in the same source, so its
	// physical span stays valid and must keep both nil fixes. The remapped
	// finding's logical span lands on the keepB/keepLongerName declaration
	// as a physical line, so offering it would overwrite unrelated source.
	for _, tt := range []struct {
		name     string
		src      string
		spanLine int
	}{
		{"line", "package p\n\ntype User struct{ Name string }\n\nfunc ok(u *User?) string {\n\treturn u.Name\n}\n\n//line remapped.lgo:12\nfunc name(u *User?) string {\n\treturn u.Name\n}\nfunc keepB() string {\n\treturn \"b-victim\"\n}\n", 13},
		{"line column", "package p\n\ntype User struct{ Name string }\n\nfunc ok(u *User?) string {\n\treturn u.Name\n}\n\n//line remapped.lgo:20:5\nfunc name(u *User?) string {\n\treturn u.Name\n}\n\nfunc keepB() string {\n\treturn \"b\"\n}\n\nfunc keepC() string {\n\treturn \"c\"\n}\nfunc keepLongerName() string {\n\treturn \"victim\"\n}\n", 21},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := writeFixture(t, "remapped.lgo", tt.src)
			diags := diagnostics(t, f)
			var okDiag, badDiag *Diagnostic
			count := 0
			for i := range diags {
				d := &diags[i]
				if d.RuleID != "correctness::nil_deref_unproven" {
					continue
				}
				count++
				switch d.Span.StartLine {
				case 6:
					okDiag = d
				case tt.spanLine:
					badDiag = d
				}
			}
			if count != 2 || okDiag == nil || badDiag == nil || len(okDiag.AutofixCandidates) != 2 || len(badDiag.AutofixCandidates) != 0 {
				t.Fatalf("diagnostics %+v, want two fixes on physical line 6 and no fixes on remapped line %d", diags, tt.spanLine)
			}
			okRange := Range{Start: startOf(t, f.src, "\treturn u.Name"), End: endOf(t, f.src, "\treturn u.Name")}
			okActions := CodeActions([]Diagnostic{*okDiag}, f.src, okRange)
			want := map[string]TextEdit{"use optional chaining with a ?? default (review before applying)": {Range: Range{Start: startOf(t, f.src, "u.Name"), End: endOf(t, f.src, "u.Name")}, NewText: `(u?.Name ?? "")`}, "return early when u is nil (review before applying)": {Range: Range{Start: okRange.Start, End: okRange.Start}, NewText: "\tif u == nil {\n\t\treturn \"\"\n\t}\n"}}
			if len(okActions) != len(want) {
				t.Fatalf("CodeActions before the directive: %d actions, want %d: %+v", len(okActions), len(want), okActions)
			}
			for _, a := range okActions {
				preview, ok := want[a.Title]
				if !ok {
					t.Errorf("action before the directive %+v", a)
					continue
				}
				checkEdit(t, a, preview)
				delete(want, a.Title)
			}
			remapped := *badDiag
			remapped.AutofixCandidates = okDiag.AutofixCandidates
			if actions := CodeActions([]Diagnostic{remapped}, f.src, wholeFile); len(actions) != 0 {
				t.Errorf("CodeActions for remapped span offered %d edits, first %+v; want none", len(actions), actions[0])
			}
		})
	}

	t.Run("atomic declaration", func(t *testing.T) {
		src := "package p\n\nimport \"sync/atomic\"\n\nvar plain int64\n\nfunc reads() int64 {\n\treturn atomic.LoadInt64(&plain)\n}\n"
		f := writeFixture(t, "atomic.lgo", src)
		diags := byRule(t, diagnostics(t, f), "portability::atomic_plain_int64")
		d := diags[0]
		if d.Span.StartLine != 5 || len(d.AutofixCandidates) != 1 || d.AutofixCandidates[0].Description != "declare plain as atomic.Int64" || d.AutofixCandidates[0].Replacement != "atomic.Int64" || len(d.AutofixCandidates[0].Edits) != 1 {
			t.Fatalf("diagnostic %+v, want declaration + call-site fix on line 5", d)
		}
		actions := CodeActions(diags, f.src, wholeFile)
		if len(actions) != 1 {
			t.Fatalf("CodeActions offered %d actions, want 1 complete multi-span action: %+v", len(actions), actions)
		}
		var edits []TextEdit
		for _, es := range actions[0].Edit.Changes {
			edits = es
		}
		if len(edits) != 2 || edits[0].NewText != "atomic.Int64" || edits[1].NewText != "plain.Load()" {
			t.Errorf("CodeActions edits = %+v, want atomic.Int64 and plain.Load()", edits)
		}
	})

	t.Run("atomic declaration incomplete", func(t *testing.T) {
		src := "package p\n\nimport \"sync/atomic\"\n\nvar Plain int64\n\nfunc reads() int64 {\n\treturn atomic.LoadInt64(&Plain)\n}\n"
		f := writeFixture(t, "atomic_exported.lgo", src)
		diags := byRule(t, diagnostics(t, f), "portability::atomic_plain_int64")
		d := diags[0]
		if d.Span.StartLine != 5 || len(d.AutofixCandidates) != 1 || len(d.AutofixCandidates[0].Edits) != 0 {
			t.Fatalf("diagnostic %+v, want declaration-only fix with no companion edits", d)
		}
		if actions := CodeActions(diags, f.src, wholeFile); len(actions) != 0 {
			t.Errorf("CodeActions offered %d edits for incomplete declaration fix, want none: %+v", len(actions), actions)
		}
	})
}

func TestCodeActionsRejectInexactColumns(t *testing.T) {
	src := []byte("package p\n\t" + strings.Repeat("a", 400) + "\nfunc keep() error {\n\treturn f()\n}\n")
	idx := newLineIndex(src)
	if _, ok := idx.position(2, compilerColumnSentinel); !ok {
		t.Fatal("the sentinel column does not resolve, so the gate would not be what refuses the edit")
	}
	boundary, ok := idx.spanRange(Span{StartLine: 2, StartCol: 2, EndLine: 2, EndCol: compilerColumnSentinel - 1})
	if !ok {
		t.Fatal("the last exact column does not resolve")
	}
	neighbor, ok := idx.spanRange(Span{StartLine: 4, StartCol: 9, EndLine: 4, EndCol: 12})
	if !ok {
		t.Fatal("the neighbor columns do not resolve")
	}
	insertAt, ok := idx.position(3, 1)
	if !ok {
		t.Fatal("the insert line does not resolve")
	}
	diag := func(name string, span Span, fixes ...Fix) Diagnostic {
		return Diagnostic{
			File: "/w/long.lgo", SchemaVersion: "1.0", Severity: "deny", RuleID: "slop::err_chain_reset",
			Message: name, Span: span, AutofixCandidates: fixes,
		}
	}
	guess := func(text string) Fix { return Fix{Description: "replace with " + text, Replacement: text} }
	refused := []Diagnostic{
		diag("end saturated", Span{StartLine: 2, StartCol: 2, EndLine: 2, EndCol: compilerColumnSentinel}, guess("WRONG-GUESS"), Fix{Description: "insert before", Replacement: "x\n", InsertBeforeLine: 3}),
		diag("start saturated", Span{StartLine: 2, StartCol: compilerColumnSentinel, EndLine: 2, EndCol: 300}, guess("START-GUESS")),
		diag("truncated", Span{StartLine: 2, StartCol: 2, EndLine: 2, EndCol: 337}, guess("TRUNC-GUESS")),
		diag("unknown", Span{StartLine: 2, StartCol: 0, EndLine: 2, EndCol: 4}, guess("UNK-GUESS")),
	}
	offered := []Diagnostic{
		diag("boundary", Span{StartLine: 2, StartCol: 2, EndLine: 2, EndCol: compilerColumnSentinel - 1}, guess("BOUNDARY")),
		diag("neighbor", Span{StartLine: 4, StartCol: 9, EndLine: 4, EndCol: 12}, Fix{Description: "add ? to propagate the error", Replacement: "f()?"}),
	}
	want := map[string]TextEdit{
		"insert before (review before applying)":                {Range: Range{Start: insertAt, End: insertAt}, NewText: "x\n"},
		"replace with BOUNDARY (review before applying)":        {Range: boundary, NewText: "BOUNDARY"},
		"add ? to propagate the error (review before applying)": {Range: neighbor, NewText: "f()?"},
	}
	actions := CodeActions(append(refused, offered...), src, wholeFile)
	if len(actions) != len(want) {
		t.Fatalf("CodeActions: %d actions, want %d: %+v", len(actions), len(want), actions)
	}
	for _, a := range actions {
		preview, ok := want[a.Title]
		if !ok {
			t.Errorf("unexpected action %+v", a)
			continue
		}
		checkEdit(t, a, preview)
		delete(want, a.Title)
	}
}

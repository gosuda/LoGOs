// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestOpenLogosTestVariants(t *testing.T) {
	for _, mode := range []string{"mixed", "testsOnly"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("GOFLAGS", "")
			t.Setenv("GOTOOLCHAIN", "local")
			t.Setenv("GOPROXY", "off")
			t.Setenv("GOWORK", "off")
			t.Setenv("GOPATH", t.TempDir())
			tc, log := wrappingToolchain(t)
			const dep = "package dep\n\nconst Value = 1\n\nfunc Read() (int, error) { return 1, nil }\n"
			const body = "() (int, error) {\n\tn := dep.Read()?\n\treturn n + dep.Value, nil\n}\n"
			const header = "\n\nimport \"example.com/m/dep\"\n\nfunc "
			const internal = "p/internal_test.lgo"
			const external = "p/external_test.lgo"
			const prod = "p/p.lgo"
			files := map[string]string{
				"go.mod":      "module example.com/m\n\ngo 1.27\n",
				"dep/dep.lgo": dep,
				internal:      "package p" + header + "Internal" + body,
				external:      "package p_test" + header + "External" + body,
			}
			open := []string{internal, external}
			if mode == "mixed" {
				files[prod] = "package p" + header + "Production" + body
				open = append(open, prod)
			}
			decl := span(findPos(t, dep, "Value", 0), len("Value"))
			f := newFixture(t, files, fixtureOptions{
				Script: func(root string) fakeScript {
					return fakeScript{
						DefinitionURI:  pathURI(virtualPath(filepath.Join(root, "dep", "dep.lgo"))),
						DefinitionName: "Value",
					}
				},
				Tune: func(_ *fixture, o *Options) {
					o.Compiler = tc
					o.HintsJSON = tc.Hints
				},
			})
			buffers := make(map[string][]byte)
			for _, rel := range open {
				buffers[f.path(rel)] = []byte(files[rel])
				f.open(rel, 1)
			}
			type requests struct{ hover, definition json.RawMessage }
			pending := make([]requests, len(open))
			for i, rel := range open {
				params := positionParams(f.uri(rel), findPos(t, files[rel], "Value", 0))
				pending[i] = requests{
					hover:      f.client.request("textDocument/hover", params),
					definition: f.client.request("textDocument/definition", params),
				}
			}
			wantPositions := make(map[string]Position)
			for i, rel := range open {
				if reply := f.client.await("textDocument/hover", pending[i].hover); len(reply.Error) != 0 {
					t.Fatalf("hover in %s: %s", rel, reply.Error)
				}
				result := f.client.await("textDocument/definition", pending[i].definition)
				sameJSON(t, rel, result.Result, []any{map[string]any{"uri": f.uri("dep/dep.lgo"), "range": decl}})
				var lowered string
				for _, msg := range f.receivedMethod("textDocument/didOpen") {
					doc := msg["textDocument"].(map[string]any)
					if doc["uri"] == f.virtURI(rel) {
						lowered = doc["text"].(string)
					}
				}
				if lowered == "" || strings.Contains(lowered, "Read()?") {
					t.Fatalf("no compiled virtual document for %s: %q", rel, lowered)
				}
				wantPositions[f.virtURI(rel)] = findPos(t, lowered, "Value", 0)
			}
			for _, method := range []string{"textDocument/hover", "textDocument/definition"} {
				seen := make(map[string]bool)
				for i := range open {
					uri, pos := forwardedPosition(t, f, method, i)
					if want, ok := wantPositions[uri]; !ok || seen[uri] || pos != want {
						t.Errorf("%s reached %s %v, want each position once: %v", method, uri, pos, wantPositions)
					}
					seen[uri] = true
				}
			}
			argv, err := os.ReadFile(log)
			if err != nil || len(strings.Split(strings.TrimSpace(string(argv)), "\n")) != 1 || !slices.Contains(strings.Fields(string(argv)), "-test") {
				t.Fatalf("want one shared test listing, got %q (%v)", argv, err)
			}
			low, err := tc.Lower(t.Context(), f.path("p"), buffers)
			if err != nil {
				t.Fatal(err)
			}
			seen := make(map[string]int)
			for _, file := range low.Files {
				seen[file.Path]++
			}
			if len(low.Missing) != 0 || len(seen) != len(open)+1 || seen[f.path("dep/dep.lgo")] != 1 {
				t.Errorf("unexpected compiled closure: %v, missing %v", seen, low.Missing)
			}
			hints, err := tc.Hints(t.Context(), f.path("p"), buffers)
			var report struct {
				Package string
				Files   []struct{ File string }
			}
			if err != nil || json.Unmarshal(hints, &report) != nil {
				t.Fatalf("variant hints: %s (%v)", hints, err)
			}
			if report.Package != "" {
				t.Errorf("hints spanning test variants claim a single package %q", report.Package)
			}
			counts := make(map[string]int)
			for _, file := range report.Files {
				counts[filepath.Base(file.File)]++
			}
			for _, rel := range open {
				if seen[f.path(rel)] != 1 || counts[filepath.Base(rel)] != 1 {
					t.Errorf("want one mapping and hint report for %s, got %v and %v", rel, seen, counts)
				}
			}
			if mode == "mixed" {
				run, err := tc.runOnce(t.Context(), f.path("p"), buffers)
				if err != nil {
					t.Fatal(err)
				}
				checkSharedVariantReports(t, run, f.path(prod))
			}
			edited := strings.Replace(files[internal], "return n", "unused := 1\n\treturn n", 1)
			f.client.notify("textDocument/didChange", map[string]any{
				"textDocument":   map[string]any{"uri": f.uri(internal), "version": 2},
				"contentChanges": []any{map[string]any{"text": edited}},
			})
			f.sync()
			params := f.client.notification(func(p map[string]any) bool {
				v, _ := number(p["version"])
				return p["uri"] == f.uri(internal) && v == 2
			})
			items, _ := params["diagnostics"].([]any)
			if len(items) != 1 {
				t.Fatalf("unsaved test diagnostics = %v, want one unused variable", items)
			}
			d := items[0].(map[string]any)
			start, _ := asPosition(d["range"].(map[string]any)["start"].(map[string]any))
			if start != findPos(t, edited, "unused", 0) || !strings.Contains(d["message"].(string), "declared and not used") {
				t.Errorf("wrong unsaved diagnostic: %v", d)
			}
			editProduction := func(version int, text string) {
				t.Helper()
				f.client.notify("textDocument/didChange", map[string]any{
					"textDocument":   map[string]any{"uri": f.uri(prod), "version": version},
					"contentChanges": []any{map[string]any{"text": text}},
				})
				res := f.client.call("textDocument/definition", positionParams(f.uri(prod), findPos(t, text, "Value", 0)))
				sameJSON(t, prod, res, []any{map[string]any{"uri": f.uri("dep/dep.lgo"), "range": decl}})
			}
			if mode == "mixed" {
				editProduction(2, "// tests open\n"+files[prod])
			}
			for _, rel := range []string{internal, external} {
				f.client.notify("textDocument/didClose", map[string]any{"textDocument": map[string]any{"uri": f.uri(rel)}})
			}
			if mode == "mixed" {
				if err := os.WriteFile(f.path(internal), []byte(edited), 0o666); err != nil {
					t.Fatal(err)
				}
				editProduction(3, "// tests closed\n\n"+files[prod])
				argv, err := os.ReadFile(log)
				lines := strings.Split(strings.TrimSpace(string(argv)), "\n")
				if err != nil || slices.Contains(strings.Fields(lines[len(lines)-1]), "-test") {
					t.Errorf("production edit still loads tests: %q (%v)", argv, err)
				}
			}
			f.sync()
			closed := make(map[string]bool)
			for _, msg := range f.receivedMethod("textDocument/didClose") {
				closed[msg["textDocument"].(map[string]any)["uri"].(string)] = true
			}
			if !closed[f.virtURI(internal)] || !closed[f.virtURI(external)] {
				t.Errorf("test documents not retired: closed %v", closed)
			}
		})
	}
}

func checkSharedVariantReports(t *testing.T, run *listRun, path string) {
	t.Helper()
	dir := filepath.Dir(path)
	var ordinary, augmented compiledPkg
	for _, p := range run.pkgs {
		if p.Dir != dir || !slices.Contains(p.GoFiles, filepath.Base(path)) {
			continue
		}
		if slices.Contains(p.GoFiles, "internal_test.lgo") {
			augmented = p
		} else {
			ordinary = p
		}
	}
	if ordinary.ImportPath == "" || augmented.ImportPath == "" || ordinary.ImportPath == augmented.ImportPath {
		t.Fatalf("expected distinct packages sharing %s, got %q and %q", path, ordinary.ImportPath, augmented.ImportPath)
	}

	shared := Diagnostic{SchemaVersion: "1.0", File: path, RuleID: "correctness::example", Severity: "warn", Message: "unproven"}
	shared.Span.StartLine, shared.Span.EndLine = 6, 6
	shared.Span.StartCol, shared.Span.EndCol = 7, 17
	want := []Diagnostic{shared, shared, shared, shared, shared}
	want[1].Span.EndCol++
	want[2].Message = "another finding"
	want[3].Severity = "deny"
	want[4].RuleID = "correctness::other"
	ordinary.LogosDiags = []json.RawMessage{toJSON(t, shared)}
	augmented.LogosDiags = nil
	for _, d := range want {
		augmented.LogosDiags = append(augmented.LogosDiags, toJSON(t, d))
	}
	got := parseCompiledDiags(nil, &overlay{}, []compiledPkg{ordinary, augmented})[dir]
	sameJSON(t, "shared production diagnostics", toJSON(t, got), want)

	// With the augmented report first, the ordinary package adds no new files.
	tc := &toolchain{last: &listRun{key: runKey(dir, nil), pkgs: []compiledPkg{augmented, ordinary}}}
	raw, err := tc.Hints(t.Context(), dir, nil)
	var report struct {
		Package string
		Files   []struct{ File string }
	}
	if err != nil || json.Unmarshal(raw, &report) != nil || report.Package != "" || len(report.Files) != 2 {
		t.Fatalf("shared-only second report: got %s (%v), want two files without a single package", raw, err)
	}
}

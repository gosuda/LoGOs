// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package base

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"cmd/internal/obj"
	"cmd/internal/src"
)

func TestSplitRuleTag(t *testing.T) {
	for _, tc := range []struct{ msg, rule, rest string }{
		{"[correctness::const_func_impure] call is impure", "correctness::const_func_impure", "call is impure"},
		{"undefined: x", "", "undefined: x"},
		{"[not a rule] text", "", "[not a rule] text"},
		{"[slop::discarded_error]", "", "[slop::discarded_error]"},
		{"x [slop::discarded_error] y", "", "x [slop::discarded_error] y"},
	} {
		rule, rest := splitRuleTag(tc.msg)
		if rule != tc.rule || rest != tc.rest {
			t.Errorf("splitRuleTag(%q) = %q, %q, want %q, %q", tc.msg, rule, rest, tc.rule, tc.rest)
		}
	}
}

func TestCompilerSeverity(t *testing.T) {
	for _, tc := range []struct{ rule, want string }{
		{"", "deny"},
		{"slop::discarded_error", "deny"},
		{"correctness::x", "forbid"},
		{"concurrency::x", "forbid"},
	} {
		if got := compilerSeverity(tc.rule); got != tc.want {
			t.Errorf("compilerSeverity(%q) = %q, want %q", tc.rule, got, tc.want)
		}
	}
}

func record(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, line)
	}
	return m
}

func TestLogosRecordFields(t *testing.T) {
	wantKeys := []string{"autofix_candidates", "file", "message", "provenance", "rule_id", "schema_version", "severity", "span"}
	compiler := record(t, logosRecord(errorMsg{logos: logosMsg{raw: "undefined: x"}}))
	lint := record(t, logosRecord(errorMsg{logos: logosMsg{raw: "m", diag: &LogosDiag{
		Rule: "slop::discarded_error", Severity: "deny", Message: "m",
		OriginExpr: "f()", OriginLine: 3, InferredType: "error",
		Fixes: []LogosFix{{Description: "d", Replacement: "f()?"}, {Description: "i", Replacement: "x", InsertBeforeLine: 4}},
	}}}))
	for name, m := range map[string]map[string]any{"compiler": compiler, "lint": lint} {
		keys := slices.Sorted(maps.Keys(m))
		if !reflect.DeepEqual(keys, wantKeys) {
			t.Errorf("%s keys = %v, want %v", name, keys, wantKeys)
		}
		if m["schema_version"] != "1.0" {
			t.Errorf("%s schema_version = %v", name, m["schema_version"])
		}
	}
	if compiler["rule_id"] != "" || compiler["severity"] != "deny" {
		t.Errorf("compiler record = %v", compiler)
	}
	fixes := lint["autofix_candidates"].([]any)
	if len(fixes) != 2 {
		t.Fatalf("fixes = %v", fixes)
	}
	if _, has := fixes[0].(map[string]any)["insert_before_line"]; has {
		t.Errorf("replace candidate carries insert_before_line: %v", fixes[0])
	}
	if fixes[1].(map[string]any)["insert_before_line"] != float64(4) {
		t.Errorf("insert candidate = %v", fixes[1])
	}
	prov := lint["provenance"].(map[string]any)
	if prov["origin_expr"] != "f()" || prov["origin_line"] != float64(3) || prov["inferred_type"] != "error" {
		t.Errorf("provenance = %v", prov)
	}
	if got := record(t, logosRecord(errorMsg{logos: logosMsg{raw: "[correctness::x] m"}}))["rule_id"]; got != "correctness::x" {
		t.Errorf("tagged compiler message rule_id = %v", got)
	}
	if got := record(t, logosRecord(errorMsg{logos: logosMsg{raw: "m", warn: true}}))["severity"]; got != "warn" {
		t.Errorf("warning severity = %v", got)
	}
}

func TestLogosRecordEmptyFixes(t *testing.T) {
	line := logosRecord(errorMsg{logos: logosMsg{raw: "m"}})
	if !strings.Contains(line, `"autofix_candidates":[]`) {
		t.Errorf("no empty array in %s", line)
	}
}

func TestByteOffset(t *testing.T) {
	name := filepath.Join(t.TempDir(), "x.go")
	if err := os.WriteFile(name, []byte("ab\ncd\n\tef\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line, col uint
		want      int
		ok        bool
	}{
		{1, 1, 0, true},
		{2, 2, 4, true},
		{3, 2, 7, true},
		{9, 1, 0, false},
		{1, 0, 0, false},
	} {
		got, ok := byteOffset(name, tc.line, tc.col)
		if got != tc.want || ok != tc.ok {
			t.Errorf("byteOffset(%d, %d) = %d, %v, want %d, %v", tc.line, tc.col, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := byteOffset(filepath.Join(t.TempDir(), "missing.go"), 1, 1); ok {
		t.Error("byteOffset of an unreadable file succeeded")
	}
}

func TestLogosReportFixesNeedPhysicalSpan(t *testing.T) {
	saved := Ctxt
	Ctxt = new(obj.Link)
	ResetErrors()
	t.Cleanup(func() {
		Ctxt = saved
		ResetErrors()
	})
	mainBase := src.NewFileBase("/w/main.lgo", "/w/main.lgo")
	otherBase := src.NewFileBase("/w/other.lgo", "/w/other.lgo")
	toMain := src.NewLinePragmaBase(src.MakePos(otherBase, 7, 1), "/w/main.lgo", "/w/main.lgo", 3, 1)
	identity := src.NewLinePragmaBase(src.MakePos(mainBase, 10, 1), "/w/main.lgo", "/w/main.lgo", 10, 1)
	shifted := src.NewLinePragmaBase(src.MakePos(mainBase, 20, 1), "/w/main.lgo", "/w/main.lgo", 30, 1)
	at := func(b *src.PosBase, line, col uint) src.XPos {
		return Ctxt.PosTable.XPos(src.MakePos(b, line, col))
	}
	for _, tc := range []struct {
		name               string
		pos, end           src.XPos
		startLine, endLine int
		startCol, endCol   int
		fixes              int
	}{
		{"physical", at(mainBase, 5, 2), at(mainBase, 5, 22), 5, 5, 2, 22, 1},
		{"identity directive", at(identity, 12, 2), at(identity, 12, 22), 12, 12, 2, 22, 1},
		{"other file mapped onto main", at(toMain, 7, 2), at(toMain, 7, 22), 3, 3, 2, 22, 0},
		{"same file remapped", at(shifted, 21, 2), at(shifted, 21, 22), 31, 31, 2, 22, 0},
		{"only end remapped", at(mainBase, 19, 2), at(shifted, 20, 9), 19, 30, 2, 9, 0},
	} {
		LogosReport(LogosDiag{
			Rule: "slop::discarded_error", Severity: "deny", Pos: tc.pos, End: tc.end, Message: tc.name,
			Fixes: []LogosFix{{Description: "add ? to propagate the error", Replacement: "f()?"}},
		})
		m := record(t, logosRecord(errorMsgs[len(errorMsgs)-1]))
		if m["file"] != "/w/main.lgo" || m["rule_id"] != "slop::discarded_error" || m["message"] != tc.name {
			t.Errorf("%s: record = %v", tc.name, m)
		}
		span := m["span"].(map[string]any)
		got := []any{span["start_line"], span["start_col"], span["end_line"], span["end_col"]}
		want := []any{float64(tc.startLine), float64(tc.startCol), float64(tc.endLine), float64(tc.endCol)}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: span = %v, want %v", tc.name, got, want)
		}
		fixes := m["autofix_candidates"].([]any)
		if len(fixes) != tc.fixes {
			t.Errorf("%s: autofix_candidates = %v, want %d", tc.name, fixes, tc.fixes)
		}
		if tc.fixes > 0 && fixes[0].(map[string]any)["replacement"] != "f()?" {
			t.Errorf("%s: replacement = %v", tc.name, fixes[0])
		}
	}
	if len(errorMsgs) != 5 || numErrors != 5 {
		t.Errorf("reported %d diagnostics, %d errors; want 5, 5", len(errorMsgs), numErrors)
	}
}

func TestLogosReportCgoOrigin(t *testing.T) {
	saved, savedTrim := Ctxt, Flag.TrimPath
	Ctxt = new(obj.Link)
	ResetErrors()
	t.Cleanup(func() {
		Ctxt, Flag.TrimPath = saved, savedTrim
		ResetErrors()
	})
	const call = `fmt.Errorf("wrap: %v", err)`
	source := "package main\n\nimport \"C\"\n\nimport \"fmt\"\n\nfunc wrap(err error) error {\n\treturn " + call + "\n}\n"
	rewritten := strings.Replace(source, `"C"`, `_ "unsafe"`, 1)
	dir := t.TempDir()
	write := func(name, text string) string {
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		return name
	}
	orig := write("src/main.go", source)
	header := "// Code generated by cmd/cgo; DO NOT EDIT.\n\n//line " + orig + ":1:1\n"
	objdir := func(name string) string { return filepath.Join(dir, name) + "=>" }
	at := func(b *src.PosBase, line, col uint) src.XPos {
		return Ctxt.PosTable.XPos(src.MakePos(b, line, col))
	}
	top := func(gen string) *src.PosBase {
		return src.NewLinePragmaBase(src.MakePos(src.NewFileBase(gen, gen), 4, 1), orig, orig, 1, 1)
	}
	cgo := top(write("b001/main.cgo1.go", header+rewritten))
	inline := src.NewLinePragmaBase(src.MakePos(cgo.Pos().Base(), 11, 9), orig, orig, 8, 9)
	other := top(write("b002/other.cgo1.go", header+rewritten))
	byHand := top(write("b003/main.cgo1.go", "// Code generated by hand.\n\n//line "+orig+":1:1\n"+rewritten))
	changed := top(write("b004/main.cgo1.go", header+strings.Replace(rewritten, call, `fmt.Errorf("wrap: %v", erx)`, 1)))
	extended := top(write("b005/main.cgo1.go", header+strings.Replace(rewritten, call, call+" // x", 1)))
	for _, tc := range []struct {
		name     string
		trim     string
		pos, end src.XPos
		fixes    int
	}{
		{"cgo copy", objdir("b001"), at(cgo, 11, 9), at(cgo, 11, 36), 1},
		{"objdir not the last rewrite", objdir("b001") + ";" + dir + "=>x", at(cgo, 11, 9), at(cgo, 11, 36), 0},
		{"no objdir rewrite", "", at(cgo, 11, 9), at(cgo, 11, 36), 0},
		{"copy outside objdir", objdir("b009"), at(cgo, 11, 9), at(cgo, 11, 36), 0},
		{"copy named for another file", objdir("b002"), at(other, 11, 9), at(other, 11, 36), 0},
		{"header not written by cgo", objdir("b003"), at(byHand, 11, 9), at(byHand, 11, 36), 0},
		{"span bytes changed", objdir("b004"), at(changed, 11, 9), at(changed, 11, 36), 0},
		{"line changed beyond the span", objdir("b005"), at(extended, 11, 9), at(extended, 11, 36), 0},
		{"later directive", objdir("b001"), at(inline, 11, 9), at(inline, 11, 36), 0},
		{"end under a later directive", objdir("b001"), at(cgo, 11, 9), at(inline, 11, 36), 0},
		{"empty span", objdir("b001"), at(cgo, 11, 9), at(cgo, 11, 9), 0},
	} {
		Flag.TrimPath = tc.trim
		LogosReport(LogosDiag{
			Rule: "slop::err_chain_reset", Severity: "deny", Pos: tc.pos, End: tc.end, Message: tc.name,
			Fixes: []LogosFix{
				{Description: "replace the verb with %w", Replacement: `fmt.Errorf("wrap: %w", err)`},
				{Description: "insert", Replacement: "x\n", InsertBeforeLine: 11},
			},
		})
		m := record(t, logosRecord(errorMsgs[len(errorMsgs)-1]))
		if m["file"] != orig {
			t.Errorf("%s: file = %v, want %s", tc.name, m["file"], orig)
		}
		fixes := m["autofix_candidates"].([]any)
		if len(fixes) != tc.fixes {
			t.Errorf("%s: autofix_candidates = %v, want %d", tc.name, fixes, tc.fixes)
			continue
		}
		if tc.fixes == 0 {
			continue
		}
		if fixes[0].(map[string]any)["replacement"] != `fmt.Errorf("wrap: %w", err)` {
			t.Errorf("%s: replacement = %v", tc.name, fixes[0])
		}
		span := m["span"].(map[string]any)
		got := []any{span["start_line"], span["start_col"], span["end_line"], span["end_col"], span["byte_offset"], span["byte_len"]}
		want := []any{float64(8), float64(9), float64(8), float64(36), float64(strings.Index(source, call)), float64(len(call))}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: span = %v, want %v", tc.name, got, want)
		}
	}
}

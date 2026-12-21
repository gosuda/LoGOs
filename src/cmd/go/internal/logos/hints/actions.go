// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/scanner"
	"go/token"
	"net/url"
	"path/filepath"
	"strings"
)

const DiagnosticVersion = "1.0"

type Span struct {
	StartLine int `json:"start_line"`
	StartCol  int `json:"start_col"`
	EndLine   int `json:"end_line"`
	EndCol    int `json:"end_col"`
}

type Fix struct {
	Description      string `json:"description"`
	Replacement      string `json:"replacement"`
	InsertBeforeLine int    `json:"insert_before_line"`
}

type Diagnostic struct {
	SchemaVersion     string `json:"schema_version"`
	Severity          string `json:"severity"`
	RuleID            string `json:"rule_id"`
	File              string `json:"file"`
	Span              Span   `json:"span"`
	Message           string `json:"message"`
	AutofixCandidates []Fix  `json:"autofix_candidates"`
}

func DecodeDiagnostic(line []byte) (Diagnostic, error) {
	var d Diagnostic
	if err := json.Unmarshal(line, &d); err != nil {
		return d, fmt.Errorf("hints: %w", err)
	}
	if d.SchemaVersion != DiagnosticVersion {
		return d, fmt.Errorf("hints: unsupported diagnostic schema version %q (want %q)", d.SchemaVersion, DiagnosticVersion)
	}
	return d, nil
}

// CodeActions offers each compiler candidate as a quick fix for review.
func CodeActions(diags []Diagnostic, src []byte, rng Range) []CodeAction {
	idx := newLineIndex(src)
	boundary := remapBoundary(src)
	if boundary == 0 {
		boundary = len(idx.starts) + 1
	}
	var actions []CodeAction
	for _, d := range diags {
		span, ok := idx.spanRange(d.Span)
		if !ok || !span.intersects(rng) {
			continue
		}
		if len(d.AutofixCandidates) == 0 || d.File == "" {
			continue
		}
		if d.Span.StartLine >= boundary || d.Span.EndLine >= boundary {
			continue
		}
		path := filepath.ToSlash(d.File)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		for _, f := range d.AutofixCandidates {
			if d.RuleID == "portability::atomic_plain_int64" {
				continue
			}
			edit := TextEdit{Range: span, NewText: f.Replacement}
			if f.InsertBeforeLine != 0 {
				if f.InsertBeforeLine >= boundary {
					continue
				}
				at, ok := idx.position(f.InsertBeforeLine, 1)
				if !ok {
					continue
				}
				edit.Range = Range{Start: at, End: at}
			}
			actions = append(actions, CodeAction{
				Title:       f.Description + " (review before applying)",
				Kind:        "quickfix",
				Diagnostics: []LSPDiagnostic{lspDiagnostic(d, span)},
				Edit:        WorkspaceEdit{Changes: map[string][]TextEdit{uri: {edit}}},
			})
		}
	}
	return actions
}

func (x lineIndex) spanRange(s Span) (Range, bool) {
	start, ok1 := x.position(s.StartLine, s.StartCol)
	end, ok2 := x.position(s.EndLine, s.EndCol)
	return Range{Start: start, End: end}, ok1 && ok2
}

func lspDiagnostic(d Diagnostic, span Range) LSPDiagnostic {
	severity := 1
	if d.Severity == "warn" {
		severity = 2
	}
	return LSPDiagnostic{Range: span, Severity: severity, Code: d.RuleID, Source: "logos", Message: d.Message}
}

func remapBoundary(src []byte) int {
	if !bytes.Contains(src, []byte("line ")) {
		return 0
	}
	fset := token.NewFileSet()
	file := fset.AddFile("", -1, len(src))
	var sc scanner.Scanner
	sc.Init(file, src, nil, 0)
	boundary := 0
	for {
		pos, tok, _ := sc.Scan()
		if tok == token.EOF {
			break
		}
		phys := file.PositionFor(pos, false)
		adj := file.PositionFor(pos, true)
		if phys == adj {
			continue
		}
		b := phys.Line
		if adj.Line < b {
			b = adj.Line
		}
		if boundary == 0 || b < boundary {
			boundary = b
		}
	}
	return boundary
}

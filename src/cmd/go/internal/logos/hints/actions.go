// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package hints

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
)

const DiagnosticVersion = "1.0"

// compilerColumnSentinel is the column the compiler records when a column
// does not fit in a position. It is not a real column, and column 0 is
// unknown. A replacement edit needs both ends strictly inside that range;
// do not guess the rest of the expression.
const compilerColumnSentinel = 255

type Span struct {
	StartLine int `json:"start_line"`
	StartCol  int `json:"start_col"`
	EndLine   int `json:"end_line"`
	EndCol    int `json:"end_col"`
}

type SpanEdit struct {
	Span        Span   `json:"span"`
	Replacement string `json:"replacement"`
}

type Fix struct {
	Description      string     `json:"description"`
	Replacement      string     `json:"replacement"`
	InsertBeforeLine int        `json:"insert_before_line"`
	Edits            []SpanEdit `json:"edits,omitempty"`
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
	hasDirective := bytes.Contains(src, []byte("line "))
	var remaps []lineRemap
	if hasDirective {
		src, remaps = maskInterpolationText(src)
	}
	var boundaryFile string
	var directives directiveMap
	var actions []CodeAction
	for _, d := range diags {
		span, ok := idx.spanRange(d.Span)
		if !ok {
			continue
		}
		if len(d.AutofixCandidates) == 0 || d.File == "" {
			continue
		}
		primaryIntersects := span.intersects(rng)
		if !primaryIntersects && !anyCompanionIntersects(idx, d.AutofixCandidates, rng) {
			continue
		}
		if hasDirective {
			if d.File != boundaryFile {
				boundaryFile = d.File
				directives = scanDirectives(src, d.File, len(idx.starts)+1, remaps)
			}
			if !directives.physical(idx, d.Span) {
				continue
			}
		}
		path := filepath.ToSlash(d.File)
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		uri := (&url.URL{Scheme: "file", Path: path}).String()
		for _, f := range d.AutofixCandidates {
			if d.RuleID == "portability::atomic_plain_int64" && len(f.Edits) == 0 {
				continue
			}
			if !primaryIntersects && !companionSliceIntersects(idx, f.Edits, rng) {
				continue
			}
			if f.InsertBeforeLine == 0 && !spanColumnsExact(d.Span) {
				continue
			}
			if f.InsertBeforeLine != 0 && len(f.Edits) > 0 {
				continue
			}
			edit := TextEdit{Range: span, NewText: f.Replacement}
			if f.InsertBeforeLine != 0 {
				if hasDirective && f.InsertBeforeLine >= directives.boundary {
					continue
				}
				at, ok := idx.position(f.InsertBeforeLine, 1)
				if !ok {
					continue
				}
				edit.Range = Range{Start: at, End: at}
			}
			edits := make([]TextEdit, 0, 1+len(f.Edits))
			edits = append(edits, edit)
			valid := true
			for _, ce := range f.Edits {
				if !spanColumnsExact(ce.Span) {
					valid = false
					break
				}
				if hasDirective && !directives.physical(idx, ce.Span) {
					valid = false
					break
				}
				ceRange, ok := idx.spanRange(ce.Span)
				if !ok {
					valid = false
					break
				}
				edits = append(edits, TextEdit{Range: ceRange, NewText: ce.Replacement})
			}
			if !valid {
				continue
			}
			if len(edits) > 1 {
				slices.SortFunc(edits, func(a, b TextEdit) int {
					return comparePositions(a.Range.Start, b.Range.Start)
				})
				if hasOverlappingEdits(edits) {
					continue
				}
			}
			actions = append(actions, CodeAction{
				Title:       f.Description + " (review before applying)",
				Kind:        "quickfix",
				Diagnostics: []LSPDiagnostic{lspDiagnostic(d, span)},
				Edit:        WorkspaceEdit{Changes: map[string][]TextEdit{uri: edits}},
			})
		}
	}
	return actions
}

func anyCompanionIntersects(idx lineIndex, fixes []Fix, rng Range) bool {
	for _, f := range fixes {
		if companionSliceIntersects(idx, f.Edits, rng) {
			return true
		}
	}
	return false
}

func companionSliceIntersects(idx lineIndex, edits []SpanEdit, rng Range) bool {
	for _, ce := range edits {
		if r, ok := idx.spanRange(ce.Span); ok && r.intersects(rng) {
			return true
		}
	}
	return false
}

func comparePositions(a, b Position) int {
	if c := cmp.Compare(a.Line, b.Line); c != 0 {
		return c
	}
	return cmp.Compare(a.Character, b.Character)
}

func hasOverlappingEdits(edits []TextEdit) bool {
	for i := 1; i < len(edits); i++ {
		if comparePositions(edits[i-1].Range.End, edits[i].Range.Start) > 0 {
			return true
		}
	}
	return false
}

func spanColumnsExact(s Span) bool {
	return s.StartCol > 0 && s.StartCol < compilerColumnSentinel && s.EndCol > 0 && s.EndCol < compilerColumnSentinel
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

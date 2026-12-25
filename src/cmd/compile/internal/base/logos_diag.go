// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package base

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"cmd/internal/logos/editmap"
	"cmd/internal/src"
)

type LogosFixEdit struct {
	Pos, End    src.XPos
	Replacement string
	origin      logosOrigin
}

type LogosFix struct {
	Description      string
	Replacement      string
	InsertBeforeLine int
	Note             string
	Edits            []LogosFixEdit
}

type LogosDiag struct {
	Rule     string
	Severity string
	Pos, End src.XPos
	Message  string
	Note     string

	OriginExpr   string
	OriginLine   int
	InferredType string
	Fixes        []LogosFix

	origin logosOrigin
}

type logosOrigin struct {
	set         bool
	offset, len int
}

type logosMsg struct {
	raw  string
	warn bool
	diag *LogosDiag
}

func LogosReport(d LogosDiag) {
	if !logosEditable(d.Pos, d.End) {
		d.origin = logosCgoOrigin(d.Pos, d.End)
		d.Fixes = verifiedReplacements(d.origin, d.Fixes)
	}
	if !logosColumnsKnown(d.Pos, d.End) {
		d.Fixes = logosKeepLineEdits(d.Fixes)
		d.origin = logosOrigin{}
	}
	if len(d.Fixes) > 0 {
		d.Fixes = logosVerifyCompanionEdits(d.Pos, d.origin.set, d.Fixes)
	}
	text := "[" + d.Rule + "] " + d.Message
	warn := d.Severity == "warn"
	if warn {
		text = "warning: " + text
	}
	msg := text + "\n"
	if d.Pos.IsKnown() {
		msg = FmtPos(d.Pos) + ": " + msg
	}
	errorMsgs = append(errorMsgs, errorMsg{
		pos:   d.Pos,
		msg:   msg,
		logos: logosMsg{raw: d.Message, warn: warn, diag: &d},
	})
	if !warn {
		numErrors++
	}
}

func verifiedReplacements(o logosOrigin, fixes []LogosFix) []LogosFix {
	if !o.set {
		return nil
	}
	var kept []LogosFix
	for _, f := range fixes {
		if f.InsertBeforeLine == 0 {
			kept = append(kept, f)
		}
	}
	return kept
}

func logosVerifyCompanionEdits(primaryPos src.XPos, cgoMapped bool, fixes []LogosFix) []LogosFix {
	primaryFile := logosFile(primaryPos)
	var kept []LogosFix
	for _, f := range fixes {
		if len(f.Edits) == 0 {
			kept = append(kept, f)
			continue
		}
		if f.InsertBeforeLine != 0 || primaryFile == "" {
			continue
		}
		edits := make([]LogosFixEdit, 0, len(f.Edits))
		ok := true
		for _, e := range f.Edits {
			if logosFile(e.Pos) != primaryFile || !logosColumnsKnown(e.Pos, e.End) {
				ok = false
				break
			}
			if cgoMapped {
				eo := logosCgoOrigin(e.Pos, e.End)
				if !eo.set {
					ok = false
					break
				}
				e.origin = eo
			} else if !logosEditable(e.Pos, e.End) {
				ok = false
				break
			}
			edits = append(edits, e)
		}
		if ok {
			f.Edits = edits
			kept = append(kept, f)
		}
	}
	return kept
}

func logosMarkWarn() {
	errorMsgs[len(errorMsgs)-1].logos.warn = true
}

// ResetErrors clears the queued error messages and the error counters.
// It is for tests that exercise error paths without exiting the process.
func ResetErrors() {
	errorMsgs = errorMsgs[:0]
	numErrors = 0
	numSyntaxErrors = 0
	lasterror = struct {
		syntax src.XPos
		other  src.XPos
		msg    string
	}{}
}

func logosText(m errorMsg) string {
	if !LogosJSON {
		return m.msg
	}
	return logosRecord(m) + "\n"
}

func printTooManyErrors(pos src.XPos) {
	if !LogosJSON {
		fmt.Printf("%v: too many errors\n", FmtPos(pos))
		return
	}
	m := errorMsg{pos: pos, logos: logosMsg{raw: "too many errors"}}
	fmt.Println(logosRecord(m))
}

type jsonSpan struct {
	StartLine  int `json:"start_line"`
	StartCol   int `json:"start_col"`
	EndLine    int `json:"end_line"`
	EndCol     int `json:"end_col"`
	ByteOffset int `json:"byte_offset"`
	ByteLen    int `json:"byte_len"`
}

type jsonProvenance struct {
	OriginExpr   string `json:"origin_expr"`
	OriginLine   int    `json:"origin_line"`
	InferredType string `json:"inferred_type"`
}

type jsonSpanEdit struct {
	Span        jsonSpan `json:"span"`
	Replacement string   `json:"replacement"`
}

type jsonFix struct {
	Description      string         `json:"description"`
	Replacement      string         `json:"replacement"`
	InsertBeforeLine int            `json:"insert_before_line,omitzero"`
	Note             string         `json:"note,omitzero"`
	Edits            []jsonSpanEdit `json:"edits,omitempty"`
}

type jsonRecord struct {
	SchemaVersion     string         `json:"schema_version"`
	Severity          string         `json:"severity"`
	RuleID            string         `json:"rule_id"`
	File              string         `json:"file"`
	Span              jsonSpan       `json:"span"`
	Message           string         `json:"message"`
	Note              string         `json:"note,omitzero"`
	Provenance        jsonProvenance `json:"provenance"`
	AutofixCandidates []jsonFix      `json:"autofix_candidates"`
}

var ruleTag = regexp.MustCompile(`^\[([a-z]+::[a-z_]+)\] `)

func logosRecord(m errorMsg) string {
	rec := jsonRecord{
		SchemaVersion:     "1.0",
		AutofixCandidates: []jsonFix{},
	}
	if d := m.logos.diag; d != nil {
		rec.RuleID, rec.Severity, rec.Message = d.Rule, d.Severity, m.logos.raw
		rec.Note = d.Note
		rec.Provenance = jsonProvenance{OriginExpr: d.OriginExpr, OriginLine: d.OriginLine, InferredType: d.InferredType}
		for _, f := range d.Fixes {
			jf := jsonFix{
				Description:      f.Description,
				Replacement:      f.Replacement,
				InsertBeforeLine: f.InsertBeforeLine,
				Note:             f.Note,
			}
			for _, e := range f.Edits {
				es := logosSpan(e.Pos, e.End)
				if e.origin.set {
					es.ByteOffset, es.ByteLen = e.origin.offset, e.origin.len
				}
				jf.Edits = append(jf.Edits, jsonSpanEdit{
					Span:        es,
					Replacement: e.Replacement,
				})
			}
			rec.AutofixCandidates = append(rec.AutofixCandidates, jf)
		}
		rec.Span = logosSpan(d.Pos, d.End)
		if d.origin.set {
			rec.Span.ByteOffset, rec.Span.ByteLen = d.origin.offset, d.origin.len
		}
		rec.File = logosFile(d.Pos)
	} else {
		rec.RuleID, rec.Message = splitRuleTag(m.logos.raw)
		rec.Severity = compilerSeverity(rec.RuleID)
		if m.logos.warn {
			rec.Severity = "warn"
		}
		rec.Span = logosSpan(m.pos, m.pos)
		rec.File = logosFile(m.pos)
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rec); err != nil {
		return fmt.Sprintf(`{"schema_version":"1.0","severity":"deny","rule_id":"","file":"","message":%q}`, err.Error())
	}
	return strings.TrimSuffix(out.String(), "\n")
}

func splitRuleTag(msg string) (rule, rest string) {
	m := ruleTag.FindStringSubmatch(msg)
	if m == nil {
		return "", msg
	}
	return m[1], msg[len(m[0]):]
}

func compilerSeverity(rule string) string {
	if strings.HasPrefix(rule, "correctness::") || strings.HasPrefix(rule, "concurrency::") {
		return "forbid"
	}
	return "deny"
}

func logosFile(pos src.XPos) string {
	if !pos.IsKnown() || Ctxt == nil {
		return ""
	}
	return Ctxt.OutermostPos(pos).RelFilename()
}

func logosSpan(pos, end src.XPos) jsonSpan {
	if !pos.IsKnown() || Ctxt == nil {
		return jsonSpan{}
	}
	p, e := logosBounds(pos, end)
	s := jsonSpan{
		StartLine: int(p.RelLine()), StartCol: int(p.RelCol()),
		EndLine: int(e.RelLine()), EndCol: int(e.RelCol()),
	}
	if !logosColumnsKnown(pos, end) {
		return s
	}
	start, ok1 := byteOffset(p.Filename(), p.Line(), p.Col())
	stop, ok2 := byteOffset(e.Filename(), e.Line(), e.Col())
	if ok1 && ok2 {
		s.ByteOffset, s.ByteLen = start, max(0, stop-start)
	}
	return s
}

// logosBounds resolves the published ends of a diagnostic span; an unknown
// or inverted end collapses onto pos.
func logosBounds(pos, end src.XPos) (src.Pos, src.Pos) {
	if !end.IsKnown() || end.Before(pos) {
		end = pos
	}
	return Ctxt.OutermostPos(pos), Ctxt.OutermostPos(end)
}

// logosEditable reports whether the logical span by which autofix edits
// are addressed is the physical source span the diagnostic was found in:
// both ends lie in one file and no line directive remaps either of them.
func logosEditable(pos, end src.XPos) bool {
	if !pos.IsKnown() || Ctxt == nil {
		return false
	}
	p, e := logosBounds(pos, end)
	return p.Filename() == e.Filename() && logosUnmapped(p) && logosUnmapped(e)
}

func logosUnmapped(p src.Pos) bool {
	return p.RelFilename() == p.Filename() && p.RelLine() == p.Line() && p.RelCol() == p.Col()
}

var logosColumnLimit = src.MakePos(nil, 1, ^uint(0)).Col()

func logosColumnKnown(col uint) bool {
	return col > 0 && col < logosColumnLimit
}

func logosColumnsKnown(pos, end src.XPos) bool {
	if !pos.IsKnown() || Ctxt == nil {
		return false
	}
	p, e := logosBounds(pos, end)
	return logosColumnKnown(p.Col()) && logosColumnKnown(p.RelCol()) &&
		logosColumnKnown(e.Col()) && logosColumnKnown(e.RelCol())
}

func logosKeepLineEdits(fixes []LogosFix) []LogosFix {
	var kept []LogosFix
	for _, f := range fixes {
		if f.InsertBeforeLine != 0 && len(f.Edits) == 0 {
			kept = append(kept, f)
		}
	}
	return kept
}

// logosCgoHeader opens the copy cmd/cgo writes of a Go source file
// (cmd/cgo/out.go writeOutput): its line directive maps the fourth line of
// the copy on to the first line of the original, and cmd/cgo marks each
// later rewrite that moves text with a directive of its own.
const logosCgoHeader = "// Code generated by cmd/cgo; DO NOT EDIT.\n\n//line "

// logosCgoOrigin trusts a cmd/cgo line mapping only when the copy sits in
// the object directory, is named for and headed by the original, and holds
// both span ends under that header. The bytes it compares and takes the
// byte range from are those of the overlay backing file that -logos.cgoback
// records for exactly that directive path, or of the directive path itself
// when the map does not name it. A backing path never comes from -trimpath
// or from rewriting the directive. The copy and those bytes must agree over
// the span's whole lines, or the origin is unset.
func logosCgoOrigin(pos, end src.XPos) logosOrigin {
	if !pos.IsKnown() || Ctxt == nil {
		return logosOrigin{}
	}
	p, e := logosBounds(pos, end)
	b := p.Base()
	at := b.Pos()
	file := at.Base()
	if e.Base() != b || file == nil || file.Pos().Base() != file ||
		at.Line() != 4 || at.Col() != 1 || b.Line() != 1 || b.Col() != 1 {
		return logosOrigin{}
	}
	gen, orig := file.Filename(), b.Filename()
	if filepath.Base(gen) != filepath.Base(strings.TrimSuffix(orig, ".go"))+".cgo1.go" || !logosObjdir(filepath.Dir(gen)) {
		return logosOrigin{}
	}
	g := logosRead(gen)
	if !bytes.HasPrefix(g.data, []byte(logosCgoHeader+orig+":1:1\n")) {
		return logosOrigin{}
	}
	srcPath, ok := logosCgoSource(orig)
	if !ok {
		return logosOrigin{}
	}
	o := logosRead(srcPath)
	gFirst, _, _, gLast, ok1 := g.bounds(p.Line(), p.Col(), e.Line(), e.Col())
	oFirst, start, stop, oLast, ok2 := o.bounds(p.RelLine(), p.RelCol(), e.RelLine(), e.RelCol())
	if !ok1 || !ok2 || !bytes.Equal(g.data[gFirst:gLast], o.data[oFirst:oLast]) {
		return logosOrigin{}
	}
	return logosOrigin{set: true, offset: start, len: stop - start}
}

func logosCgoSource(orig string) (string, bool) {
	if LogosCgoBack == "" {
		return orig, true
	}
	data, err := os.ReadFile(LogosCgoBack)
	if err != nil {
		return "", false
	}
	var overlay map[string]string
	if err := json.Unmarshal(data, &overlay); err != nil {
		return "", false
	}
	if backed, ok := overlay[orig]; ok {
		if backed == "" {
			return "", false
		}
		return backed, true
	}
	return orig, true
}

// logosObjdir reports whether dir is the object directory of this compile,
// which the go command passes as the last -trimpath rewrite, to nothing
// (cmd/go/internal/work.(*Action).trimpath).
func logosObjdir(dir string) bool {
	rewrite := Flag.TrimPath[strings.LastIndexByte(Flag.TrimPath, ';')+1:]
	from, ok := strings.CutSuffix(rewrite, "=>")
	return ok && from != "" && filepath.Clean(from) == dir
}

type logosSourceText struct {
	data   []byte
	starts []int
}

var logosTexts = make(map[string]*logosSourceText)

func logosRead(name string) *logosSourceText {
	t, ok := logosTexts[name]
	if !ok {
		t = new(logosSourceText)
		if data, err := os.ReadFile(name); err == nil {
			t.data, t.starts = data, editmap.LineStarts(data)
		}
		logosTexts[name] = t
	}
	return t
}

func (t *logosSourceText) bounds(l0, c0, l1, c1 uint) (first, start, stop, last int, ok bool) {
	if l0 == 0 || c0 == 0 || c1 == 0 || l1 < l0 || int(l1) > len(t.starts) {
		return 0, 0, 0, 0, false
	}
	first = t.starts[l0-1]
	start, stop, last = first+int(c0)-1, t.starts[l1-1]+int(c1)-1, t.lineEnd(l1)
	return first, start, stop, last, start <= t.lineEnd(l0) && stop <= last && start < stop
}

func (t *logosSourceText) lineEnd(line uint) int {
	if int(line) < len(t.starts) {
		return t.starts[line] - 1
	}
	return len(t.data)
}

func byteOffset(name string, line, col uint) (int, bool) {
	starts := logosRead(name).starts
	if line == 0 || int(line) > len(starts) || col == 0 {
		return 0, false
	}
	return starts[line-1] + int(col) - 1, true
}

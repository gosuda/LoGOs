// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"cmd/go/internal/cfg"
)

const codeInvalidParams = -32602

type FormatFunc func(ctx context.Context, path string, src []byte) ([]byte, error)

type textEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

func (t *toolchain) Format(ctx context.Context, path string, src []byte) ([]byte, error) {
	name := filepath.Base(path)
	if name == "" || name == "." {
		name = "input.lgo"
	}
	cmd := exec.CommandContext(ctx, t.exe, "tool", "compile", "-logos.mode=fmt", "-logos.fmtfile="+name, "-")
	cmd.Args[0] = "logos"
	cmd.Env = cfg.SelfEnv(cmd.Environ())
	cmd.Stdin = bytes.NewReader(src)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(se.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("logos fmt: %s", msg)
	}
	return so.Bytes(), nil
}

type formatSnapshot struct {
	doc     *document
	outside bool
	open    bool
	version int
	text    *text
}

func (p *Proxy) captureFormatSnapshot(path string) (formatSnapshot, error) {
	if doc := p.outside[path]; doc != nil {
		if doc.text == nil {
			return formatSnapshot{}, fmt.Errorf("cannot format oversized document %s", filepath.Base(path))
		}
		return formatSnapshot{doc: doc, outside: true, open: true, version: doc.version, text: doc.text}, nil
	}
	p.st.mu.Lock()
	if doc := p.st.docs[path]; doc != nil && doc.text != nil {
		snap := formatSnapshot{doc: doc, open: true, version: doc.version, text: doc.text}
		p.st.mu.Unlock()
		return snap, nil
	}
	if p.st.oversized[path] != nil {
		p.st.mu.Unlock()
		return formatSnapshot{}, fmt.Errorf("cannot format oversized document %s", filepath.Base(path))
	}
	p.st.mu.Unlock()

	if p.contain(path) == "" && !dirHasModuleContext(filepath.Dir(path)) {
		return formatSnapshot{}, fmt.Errorf("document %s is outside workspace", filepath.Base(path))
	}
	info, err := os.Stat(path)
	if err != nil {
		return formatSnapshot{}, err
	}
	if info.Size() > maxDocBytes {
		return formatSnapshot{}, fmt.Errorf("cannot format oversized document %s", filepath.Base(path))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return formatSnapshot{}, err
	}
	return formatSnapshot{text: newText(data)}, nil
}

func (p *Proxy) formatSnapshotCurrent(path string, snap formatSnapshot) bool {
	if snap.outside {
		cur := p.outside[path]
		return cur == snap.doc && cur != nil && cur.version == snap.version && cur.text == snap.text
	}
	p.st.mu.Lock()
	defer p.st.mu.Unlock()
	if snap.open {
		cur := p.st.docs[path]
		return cur == snap.doc && cur != nil && cur.version == snap.version && cur.text == snap.text
	}
	if p.st.docs[path] != nil || p.st.oversized[path] != nil {
		return false
	}
	return diskEqual(path, snap.text.data)
}

func (p *Proxy) formatFn() FormatFunc {
	if p.opts.Format != nil {
		return p.opts.Format
	}
	if tc, ok := p.opts.Compiler.(*toolchain); ok {
		return tc.Format
	}
	return nil
}

func (p *Proxy) formatLogos(ctx context.Context, m *message, _ any, path string) {
	formatFn := p.formatFn()
	if formatFn == nil {
		p.declineFormatting(m)
		return
	}
	var rangeReq *Range
	if m.Method == "textDocument/rangeFormatting" {
		var rp struct {
			Range *Range `json:"range"`
		}
		if err := json.Unmarshal(m.Params, &rp); err != nil || rp.Range == nil {
			p.fail(m.ID, codeInvalidParams, "invalid rangeFormatting params")
			return
		}
		rangeReq = rp.Range
	}
	snap, err := p.captureFormatSnapshot(path)
	if err != nil {
		p.fail(m.ID, codeRequestFailed, err.Error())
		return
	}
	if rangeReq != nil {
		startOff, ok1 := snap.text.checkedOffset(rangeReq.Start)
		endOff, ok2 := snap.text.checkedOffset(rangeReq.End)
		if !ok1 || !ok2 || startOff > endOff {
			p.fail(m.ID, codeInvalidParams, "formatting range out of bounds")
			return
		}
	}
	if !p.track(m.ID, pending{method: m.Method, path: path}) {
		p.fail(m.ID, codeRequestFailed, "too many pending requests")
		return
	}
	defer p.finish(m.ID)

	formatted, err := formatFn(ctx, path, snap.text.data)

	p.mu.Lock()
	_, active := p.pending[string(m.ID)]
	p.mu.Unlock()
	if !active {
		p.fail(m.ID, codeRequestCancelled, "request canceled")
		return
	}
	if err != nil {
		p.fail(m.ID, codeRequestFailed, err.Error())
		return
	}
	if !p.formatSnapshotCurrent(path, snap) {
		p.fail(m.ID, codeRequestFailed, "document modified during formatting")
		return
	}
	if usesCRLF(snap.text.data) {
		formatted = toCRLF(formatted)
	}
	var edits []textEdit
	if rangeReq != nil {
		edits = rangeFormatTextEdits(snap.text, formatted, *rangeReq)
	} else {
		edits = fullFormatTextEdits(snap.text, formatted)
	}
	p.respond(m.ID, edits)
}

func usesCRLF(data []byte) bool {
	return bytes.Contains(data, []byte("\r\n")) && !containsBareCR(data)
}

func toCRLF(lf []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(lf) + bytes.Count(lf, []byte("\n")))
	for i := range lf {
		if lf[i] == '\n' && (i == 0 || lf[i-1] != '\r') {
			out.WriteByte('\r')
		}
		out.WriteByte(lf[i])
	}
	return out.Bytes()
}

func splitLinesKeepTerm(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(data); i++ {
		switch data[i] {
		case '\n':
			lines = append(lines, string(data[start:i+1]))
			start = i + 1
		case '\r':
			if i+1 < len(data) && data[i+1] == '\n' {
				lines = append(lines, string(data[start:i+2]))
				i++
				start = i + 1
			} else {
				lines = append(lines, string(data[start:i+1]))
				start = i + 1
			}
		}
	}
	if start < len(data) {
		lines = append(lines, string(data[start:]))
	}
	return lines
}

func lineStartPos(orig *text, lineIdx int, totalLines int) Position {
	if lineIdx >= totalLines {
		return orig.position(len(orig.data))
	}
	return orig.position(orig.starts[lineIdx])
}

func fullFormatTextEdits(orig *text, formatted []byte) []textEdit {
	if bytes.Equal(orig.data, formatted) {
		return []textEdit{}
	}
	origLines := splitLinesKeepTerm(orig.data)
	fmtLines := splitLinesKeepTerm(formatted)

	prefix := 0
	for prefix < len(origLines) && prefix < len(fmtLines) && origLines[prefix] == fmtLines[prefix] {
		prefix++
	}
	origEnd := len(origLines)
	fmtEnd := len(fmtLines)
	for origEnd > prefix && fmtEnd > prefix && origLines[origEnd-1] == fmtLines[fmtEnd-1] {
		origEnd--
		fmtEnd--
	}
	return []textEdit{{
		Range: Range{
			Start: lineStartPos(orig, prefix, len(origLines)),
			End:   lineStartPos(orig, origEnd, len(origLines)),
		},
		NewText: strings.Join(fmtLines[prefix:fmtEnd], ""),
	}}
}

type lineHunk struct {
	origStart int
	origEnd   int
	fmtStart  int
	fmtEnd    int
}

func rangeFormatTextEdits(orig *text, formatted []byte, rng Range) []textEdit {
	if bytes.Equal(orig.data, formatted) {
		return []textEdit{}
	}
	origLines := splitLinesKeepTerm(orig.data)
	fmtLines := splitLinesKeepTerm(formatted)
	hunks := diffLineHunks(origLines, fmtLines)

	reqStart := rng.Start.Line
	reqEnd := rng.End.Line
	if rng.End.Character == 0 && reqEnd > reqStart {
		reqEnd--
	}

	edits := make([]textEdit, 0, len(hunks))
	for _, h := range hunks {
		if !hunkOverlapsRange(h, reqStart, reqEnd) {
			continue
		}
		edits = append(edits, textEdit{
			Range: Range{
				Start: lineStartPos(orig, h.origStart, len(origLines)),
				End:   lineStartPos(orig, h.origEnd, len(origLines)),
			},
			NewText: strings.Join(fmtLines[h.fmtStart:h.fmtEnd], ""),
		})
	}
	return edits
}

func hunkOverlapsRange(h lineHunk, reqStart, reqEnd int) bool {
	if h.origStart == h.origEnd {
		return h.origStart >= reqStart && h.origStart <= reqEnd+1
	}
	return h.origStart <= reqEnd && h.origEnd-1 >= reqStart
}

func diffLineHunks(a, b []string) []lineHunk {
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	aEnd, bEnd := len(a), len(b)
	for aEnd > p && bEnd > p && a[aEnd-1] == b[bEnd-1] {
		aEnd--
		bEnd--
	}
	if p == aEnd && p == bEnd {
		return nil
	}
	subA, subB := a[p:aEnd], b[p:bEnd]
	n, m := len(subA), len(subB)
	if n*m > 1_000_000 {
		return []lineHunk{{origStart: p, origEnd: aEnd, fmtStart: p, fmtEnd: bEnd}}
	}
	dp := make([]int, (n+1)*(m+1))
	stride := m + 1
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if subA[i] == subB[j] {
				dp[i*stride+j] = dp[(i+1)*stride+(j+1)] + 1
			} else {
				down := dp[(i+1)*stride+j]
				right := dp[i*stride+(j+1)]
				if down >= right {
					dp[i*stride+j] = down
				} else {
					dp[i*stride+j] = right
				}
			}
		}
	}
	var hunks []lineHunk
	i, j := 0, 0
	for i < n || j < m {
		if i < n && j < m && subA[i] == subB[j] {
			i++
			j++
			continue
		}
		i0, j0 := i, j
		for i < n || j < m {
			if i < n && j < m && subA[i] == subB[j] {
				break
			}
			if i < n && (j == m || dp[(i+1)*stride+j] >= dp[i*stride+(j+1)]) {
				i++
			} else {
				j++
			}
		}
		hunks = append(hunks, lineHunk{
			origStart: p + i0,
			origEnd:   p + i,
			fmtStart:  p + j0,
			fmtEnd:    p + j,
		})
	}
	return hunks
}

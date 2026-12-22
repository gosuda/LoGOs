// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"path/filepath"
	"testing"

	"cmd/go/internal/logos/hints"
)

func TestCopiedTryOperandsRespectFileIdentity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.lgo")
	backing := filepath.Join(dir, "overlay", "a.lgo")
	src := []byte(aLgo)
	out, edits, _ := lowerQuestion(src)
	pm, err := newPosMap(src, out, edits)
	if err != nil {
		t.Fatal(err)
	}
	question := hints.Position(findPos(t, aLgo, "?", 0))
	operand := hints.Position(findPos(t, aLgo, "os.ReadFile", 0))
	report := hints.Report{Version: hints.SchemaVersion, Package: "example.com/p"}
	for _, name := range []string{filepath.Join(dir, "other", "a.lgo"), "other/a.lgo", path, "a.lgo", backing, "example.com/p/a.lgo"} {
		report.Files = append(report.Files, hints.File{File: name, Sites: []hints.Site{{
			Kind: hints.SiteTry, Range: hints.Range{Start: question, End: hints.Position(shift(Position(question), 1))},
		}}})
	}
	raw := includeCopiedTryOperands(toJSON(t, report), dir, map[string]string{backing: path}, map[string]*lowered{path: {pm: pm}})
	got, err := hints.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []hints.Position{question, question, operand, operand, operand, operand} {
		if start := got.Files[i].Sites[0].Range.Start; start != want {
			t.Errorf("%s: start = %v, want %v", got.Files[i].File, start, want)
		}
	}
}

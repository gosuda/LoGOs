// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lsp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestOutsideModuleFreeHover(t *testing.T) {
	_, tc := realWorkspace(t)
	t.Setenv("GOWORK", "off")
	t.Setenv("GO111MODULE", "on")

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "a.lgo")
	if err := os.WriteFile(path, []byte(aLgo), 0o666); err != nil {
		t.Fatal(err)
	}
	unsaved := "// unsaved\n" + aLgo
	ctx := t.Context()

	low, err := tc.Lower(ctx, dir, map[string][]byte{path: []byte(unsaved)})
	if err != nil {
		t.Fatalf("Lower in a module-free directory = %v, want a lowering of the unsaved %s", err, path)
	}
	if len(low.Files) != 1 || low.Files[0].Path != path || len(low.Missing) != 0 {
		t.Fatalf("Lower in a module-free directory = %+v, want the one file %s lowered", low, path)
	}
	file := low.Files[0]
	if string(file.Src) != unsaved {
		t.Fatalf("source read by the compiler = %q, want the unsaved text %q", file.Src, unsaved)
	}
	pm, err := newPosMap(file.Src, file.Out, file.Map)
	if err != nil {
		t.Fatalf("the compiler's edit map does not fit its texts: %v", err)
	}
	out := string(file.Out)
	if !strings.Contains(out, "os.ReadFile(path)") || strings.Contains(out, "?\n") {
		t.Errorf("lowered text does not hold the lowered statement:\n%s", out)
	}
	operand := shift(findPos(t, unsaved, "ReadFile(path)?", 0), len("ReadFile("))
	lowPos := pm.toLowered(operand)
	if got := lineOf(out, lowPos.Line)[lowPos.Character:]; !strings.HasPrefix(got, "path)") {
		t.Errorf("operand %v maps to lowered %v, which starts %q", operand, lowPos, got)
	}
	if back := pm.toOriginal(lowPos); back != operand {
		t.Errorf("operand round trip %v -> %v -> %v", operand, lowPos, back)
	}
	if onDisk, err := os.ReadFile(path); err != nil || string(onDisk) != aLgo {
		t.Errorf("file on disk = %q, %v, want the unsaved text kept only in the buffer", onDisk, err)
	}
	if got := listDir(t, dir); !slices.Equal(got, []string{"a.lgo"}) {
		t.Errorf("standalone directory holds %v after lowering, want only a.lgo", got)
	}

	broken := strings.Replace(unsaved, "return string(data), nil", "x := 1\n\treturn string(data), nil", 1)
	low, err = tc.Lower(ctx, dir, map[string][]byte{path: []byte(broken)})
	if err != nil {
		t.Fatal(err)
	}
	if len(low.Files) != 0 || !slices.Equal(low.Missing, []string{path}) {
		t.Errorf("lowering of the broken standalone package = %+v, want %s missing", low, path)
	}
	diags, err := tc.Diagnose(ctx, dir, map[string][]byte{path: []byte(broken)})
	if err != nil {
		t.Fatal(err)
	}
	wantLine := strings.Count(broken[:strings.Index(broken, "x := 1")], "\n") + 1
	var found bool
	for _, d := range diags {
		if d.File == path && strings.Contains(d.Message, "declared and not used") && d.Span.StartLine == wantLine {
			found = true
		}
	}
	if !found {
		t.Errorf("diagnostics = %+v, want declared and not used at line %d of %s", diags, wantLine, path)
	}
}

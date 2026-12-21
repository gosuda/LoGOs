// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"path/filepath"
	"testing"

	"cmd/go/internal/logos/settings"
)

func TestWorkspaceMemberSymlinkParent(t *testing.T) {
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	base := t.TempDir()
	phys := filepath.Join(base, "real", "mod")
	lex := filepath.Join(base, "mod")
	write(filepath.Join(phys, "logos.toml"), "[build]\ncgo = \"allow\"\n")
	write(filepath.Join(phys, "a.lgo"), "package p\n")
	write(filepath.Join(lex, "logos.toml"), "[build]\ncgo = \"forbid\"\n")
	if err := os.MkdirAll(filepath.Join(base, "real", "sub"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(base, "real", "sub"), filepath.Join(base, "link")); err != nil {
		t.Skip("symlink unavailable")
	}
	workFile := filepath.Join(base, "go.work")
	write(workFile, "go 1.23\n\nuse ./link/../mod\n")

	roots := workspaceMemberRoots(workFile)
	if len(roots) != 1 {
		t.Fatalf("workspaceMemberRoots(%q) = %d roots, want 1", workFile, len(roots))
	}
	if allow, _ := settings.ModuleAt(lex).CgoAllow("", "example.com/m"); allow {
		t.Fatalf("fixture: lexical sibling %q allows cgo, want its forbid policy to discriminate", lex)
	}
	m := settings.ModuleAt(roots[0])
	if m.Err != nil || m.File == nil {
		t.Fatalf("ModuleAt(workspaceMemberRoots(%q)[0]) = {err: %v, file: %v}, want the parsed physical-root file", workFile, m.Err, m.File)
	}
	if !m.Logos() {
		t.Errorf("workspace member ModuleAt(...).Logos() = false, want true from the physical root (real/mod)")
	}
	if enabled, opinion := m.CgoOpinion(""); !enabled || !opinion {
		t.Errorf("workspace member ModuleAt(...).CgoOpinion(\"\") = (%v, %v), want (true, true) from the physical root's cgo = \"allow\"", enabled, opinion)
	}
	if allow, msg := m.CgoAllow("", "example.com/m"); !allow || msg != "" {
		t.Errorf("workspace member ModuleAt(...).CgoAllow(\"\", \"example.com/m\") = (%v, %q), want (true, \"\") from the physical root's cgo = \"allow\"; the lexical sibling denies cgo", allow, msg)
	}
}

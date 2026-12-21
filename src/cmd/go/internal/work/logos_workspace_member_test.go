// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"path/filepath"
	"runtime"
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
	lexAllow, lexMsg := settings.ModuleAt(lex).CgoAllow("", "example.com/m")
	if lexAllow || lexMsg == "" {
		t.Fatalf("fixture: lexical sibling %q allows cgo, want its forbid policy to discriminate", lex)
	}
	wantRoot, wantAllow, wantMsg := phys, true, ""
	if runtime.GOOS == "windows" {
		wantRoot, wantAllow, wantMsg = lex, false, lexMsg
	}
	m := settings.ModuleAt(roots[0])
	if m.Err != nil || m.File == nil {
		t.Fatalf("ModuleAt(%q) = {err: %v, file: %v}, want the parsed file at %q", roots[0], m.Err, m.File, wantRoot)
	}
	if got := m.Logos(); got != wantAllow {
		t.Errorf("ModuleAt(%q).Logos() = %v, want %v from %q", roots[0], got, wantAllow, wantRoot)
	}
	if enabled, opinion := m.CgoOpinion(""); enabled != wantAllow || opinion != wantAllow {
		t.Errorf("ModuleAt(%q).CgoOpinion(\"\") = (%v, %v), want (%v, %v) from %q", roots[0], enabled, opinion, wantAllow, wantAllow, wantRoot)
	}
	if allow, msg := m.CgoAllow("", "example.com/m"); allow != wantAllow || msg != wantMsg {
		t.Errorf("ModuleAt(%q).CgoAllow(\"\", \"example.com/m\") = (%v, %q), want (%v, %q) from %q", roots[0], allow, msg, wantAllow, wantMsg, wantRoot)
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package next

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRemapMultipleEarlierEdits(t *testing.T) {
	shrink := []wireEdit{
		{StartLine: 1, EndLine: 10, Replacement: "x"},
		{StartLine: 25, EndLine: 28, Replacement: "y"},
	}
	if got := remap(shrink, 30); got != 18 {
		t.Fatalf("shrink: got %d, want 18", got)
	}
	grow := []wireEdit{
		{StartLine: 1, EndLine: 2, Replacement: strings.Repeat("z\n", 19) + "z"},
		{StartLine: 15, EndLine: 16, Replacement: "q"},
	}
	if got := remap(grow, 10); got != 28 {
		t.Fatalf("grow: got %d, want 28", got)
	}
	rev := []wireEdit{shrink[1], shrink[0]}
	if got := remap(rev, 30); got != 18 {
		t.Fatalf("reversed: got %d, want 18", got)
	}
}

func TestWalkGoFilesSkipsNestedModule(t *testing.T) {
	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "go.mod"), "module example.com/root\n\ngo 1.22\n")
	write(filepath.Join(dir, "a.go"), "package root\n")
	write(filepath.Join(dir, "tools", "go.mod"), "module example.com/tools\n\ngo 1.22\n")
	write(filepath.Join(dir, "tools", "b.go"), "package tools\n")

	known := walkGoFiles(dir)
	var rels []string
	for _, rel := range known {
		rels = append(rels, rel)
		if rel == "tools/b.go" || rel == filepath.Join("tools", "b.go") {
			t.Fatalf("descended into nested module, rel=%s known=%#v", rel, known)
		}
	}
	if len(rels) != 1 || rels[0] != "a.go" {
		t.Fatalf("rels=%#v, want [a.go]", rels)
	}
}

func TestAssignTasksStandaloneVerifyCmd(t *testing.T) {
	standalone := &scanState{
		files:      map[string]*fileWork{},
		order:      []string{"gen.go"},
		standalone: map[string]bool{"gen.go": true},
	}
	standalone.assignTasks()
	if len(standalone.tasks) != 1 {
		t.Fatalf("standalone tasks = %d, want 1", len(standalone.tasks))
	}
	verify := standalone.tasks[0].VerifyCmd
	if !strings.Contains(verify, "logos build -o <temporary-output> gen.lgo") {
		t.Fatalf("standalone verification_cmd = %q, want named-file build of gen.lgo", verify)
	}
	if strings.Contains(verify, "logos list") {
		t.Fatalf("standalone verification_cmd = %q, must not prescribe a directory build", verify)
	}
	for _, want := range []string{"package directory", "target", "tags", "matching settings"} {
		if !strings.Contains(verify, want) {
			t.Fatalf("standalone verification_cmd = %q, want substring %q", verify, want)
		}
	}

	member := &scanState{
		files: map[string]*fileWork{},
		order: []string{"skipped.go"},
	}
	member.assignTasks()
	if len(member.tasks) != 1 {
		t.Fatalf("member tasks = %d, want 1", len(member.tasks))
	}
	if verify := member.tasks[0].VerifyCmd; !strings.Contains(verify, "logos list -json .") || !strings.Contains(verify, "logos build .") {
		t.Fatalf("member verification_cmd = %q, want directory verification", verify)
	}
}

func TestAssignTasksStandaloneVerifyCmdSubdirShellQuote(t *testing.T) {
	for _, tc := range []struct {
		name    string
		rel     string
		want    string
		notWant string
	}{
		{"subdir uses basename", "tools/gen.go", "logos build -o <temporary-output> gen.lgo", "tools/gen.lgo"},
		{"semicolon is shell-quoted", "gen;touch pwned.go", "logos build -o <temporary-output> 'gen;touch pwned.lgo'", ""},
		{"single quote and substitution are shell-quoted", "gen'$(touch pwned).go", `logos build -o <temporary-output> 'gen'"'"'$(touch pwned).lgo'`, ""},
		{"non-ASCII filename is not shell-quoted", "générateur.go", "logos build -o <temporary-output> générateur.lgo", "'générateur.lgo'"},
		{"percent reference is literal in the shown command", "gen%TMP%.go", "logos build -o <temporary-output> gen%TMP%.lgo", ""},
	} {
		state := &scanState{
			files:      map[string]*fileWork{},
			order:      []string{tc.rel},
			standalone: map[string]bool{tc.rel: true},
		}
		state.assignTasks()
		if len(state.tasks) != 1 {
			t.Fatalf("%s: tasks = %d, want 1", tc.name, len(state.tasks))
		}
		verify := state.tasks[0].VerifyCmd
		if !strings.Contains(verify, tc.want) {
			t.Fatalf("%s: verification_cmd = %q, want substring %q", tc.name, verify, tc.want)
		}
		if tc.notWant != "" && strings.Contains(verify, tc.notWant) {
			t.Fatalf("%s: verification_cmd = %q, must not contain %q", tc.name, verify, tc.notWant)
		}
		for _, want := range []string{"POSIX shell quoting", "in PowerShell", "Windows Command Prompt", "filename containing %, which Command Prompt expands even inside double quotes"} {
			if !strings.Contains(verify, want) {
				t.Fatalf("%s: verification_cmd = %q, want substring %q", tc.name, verify, want)
			}
		}
	}
}

func TestIsStandaloneTool(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  string
		want bool
	}{
		{"generator beside a library", "//go:build ignore\n\npackage main\n\nfunc main() {}\n", true},
		{"legacy build line", "// +build ignore\n\npackage main\n\nfunc main() {}\n", true},
		{"ignored library file", "//go:build ignore\n\npackage sample\n", false},
		{"ordinary main package", "package main\n\nfunc main() {}\n", false},
		{"main for another target", "//go:build linux\n\npackage main\n\nfunc main() {}\n", false},
		{"negated ignore", "//go:build !ignore\n\npackage main\n\nfunc main() {}\n", false},
		{"ignore-like tag", "//go:build ignorefoo\n\npackage main\n\nfunc main() {}\n", false},
		{"constraint after the package clause", "package main\n\n//go:build ignore\n", false},
		{"legacy line without separating blank line", "// +build ignore\npackage main\n\nfunc main() {}\n", false},
		{"modern constraint overrides legacy ignore", "//go:build linux\n// +build ignore\n\npackage main\n", false},
		{"modern ignore overrides legacy linux", "//go:build ignore\n// +build linux\n\npackage main\n", true},
		{"modern constraint after blank line overrides legacy ignore", "// +build ignore\n\n//go:build linux\n\npackage main\n", false},
		{"ignore and windows", "//go:build ignore && windows\n\npackage main\n", true},
		{"go:build inside block comment", "/*\n//go:build ignore\n*/\n\npackage main\n", false},
		{"UTF-8 BOM before generator constraint", "\xef\xbb\xbf//go:build ignore\n\npackage main\n\nfunc main() {}\n", true},
	} {
		if got := isStandaloneTool([]byte(tc.src)); got != tc.want {
			t.Fatalf("%s: isStandaloneTool = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestShellQuoteWord(t *testing.T) {
	for _, tc := range []struct {
		name    string
		word    string
		want    string
		notWant string
	}{
		{"non-ASCII unquoted", "générateur.lgo", "générateur.lgo", "'générateur.lgo'"},
		{"space/semicolon/substitution single-quoted", "gen file;$(touch pwned).lgo", "'gen file;$(touch pwned).lgo'", `"`},
		{"embedded single quote escaped", "gen'file.lgo", `'gen'"'"'file.lgo'`, ""},
	} {
		got := shellQuoteWord(tc.word)
		if got != tc.want {
			t.Fatalf("%s: shellQuoteWord(%q) = %q, want %q", tc.name, tc.word, got, tc.want)
		}
		if tc.notWant != "" && strings.Contains(got, tc.notWant) {
			t.Fatalf("%s: shellQuoteWord(%q) = %q, must not contain %q", tc.name, tc.word, got, tc.notWant)
		}
	}
}

func TestWalkGoFilesSkipsSymlinkToDirectory(t *testing.T) {
	dir := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "go.mod"), "module example.com/root\n\ngo 1.22\n")
	write(filepath.Join(dir, "a.go"), "package root\n")
	write(filepath.Join(dir, "assets", "file.txt"), "asset\n")
	if err := os.Symlink(filepath.Join(dir, "assets"), filepath.Join(dir, "alias.go")); err != nil {
		t.Skipf("cannot create symlink to directory: %v", err)
	}
	if err := os.Symlink("a.go", filepath.Join(dir, "link.go")); err != nil {
		t.Skipf("cannot create symlink to file: %v", err)
	}

	known := walkGoFiles(dir)
	if len(known) != 2 {
		t.Fatalf("known = %#v, want exactly [a.go link.go]", known)
	}
	seen := map[string]bool{}
	for _, rel := range known {
		seen[rel] = true
		if rel == "alias.go" || rel == filepath.Join("alias.go") {
			t.Fatalf("included symlink to directory, rel=%s known=%#v", rel, known)
		}
	}
	if !seen["a.go"] || !seen["link.go"] {
		t.Fatalf("known = %#v, want exactly [a.go link.go]", known)
	}
	if seen["alias.go"] {
		t.Fatalf("known = %#v, must not contain alias.go", known)
	}
}

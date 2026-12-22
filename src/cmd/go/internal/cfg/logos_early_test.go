// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"path/filepath"
	"testing"

	"cmd/go/internal/fsys"
)

func TestSplitGoCommand(t *testing.T) {
	cases := map[string]struct {
		args     []string
		cmd      string
		restLen  int
		restLast string
	}{
		"command with args": {
			args:     []string{"build", "-o", "x", "."},
			cmd:      "build",
			restLen:  3,
			restLast: ".",
		},
		"leading flags skipped": {
			args:     []string{"-x", "test", "./..."},
			cmd:      "test",
			restLen:  1,
			restLast: "./...",
		},
		"no command": {
			args: []string{"-x"},
			cmd:  "",
		},
		"empty": {
			args: nil,
			cmd:  "",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cmd, rest := splitGoCommand(tc.args)
			if cmd != tc.cmd {
				t.Errorf("splitGoCommand(%q) cmd = %q, want %q", tc.args, cmd, tc.cmd)
			}
			if len(rest) != tc.restLen {
				t.Errorf("splitGoCommand(%q) rest = %q, want length %d", tc.args, rest, tc.restLen)
			}
			if tc.restLen > 0 && rest[len(rest)-1] != tc.restLast {
				t.Errorf("splitGoCommand(%q) last = %q, want %q", tc.args, rest[len(rest)-1], tc.restLast)
			}
		})
	}
}

// writeLogosModule writes a module whose root package is LoGOs-only.
func writeLogosModule(t *testing.T, root, modPath string) {
	t.Helper()
	writeFile(t, filepath.Join(root, "go.mod"), "module "+modPath+"\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "main.lgo"), "package main\n\nfunc main() {}\n")
}

// writeGoModule writes a module with one Go package under root.
func writeGoModule(t *testing.T, root, modPath string) {
	t.Helper()
	writeFile(t, filepath.Join(root, "go.mod"), "module "+modPath+"\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "main.go"), "package main\n\nfunc main() {}\n")
}

func TestNamedLogosTargetCwd(t *testing.T) {
	root := t.TempDir()
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(filepath.Join(root, "l"))
	if reason, ok := namedLogosTarget("build", nil); !ok {
		t.Errorf("namedLogosTarget(nil) in a LoGOs-only dir = false, want true")
	} else if reason == "" {
		t.Errorf("namedLogosTarget(nil) returned an empty reason")
	}

	pure := t.TempDir()
	writeGoModule(t, pure, "example.com/pure")
	t.Chdir(pure)
	if _, ok := namedLogosTarget("build", nil); ok {
		t.Errorf("namedLogosTarget(nil) in a pure Go dir = true, want false")
	}
}

func TestArgTargetHoldsLogos(t *testing.T) {
	root := t.TempDir()
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	t.Chdir(root)

	cases := map[string]struct {
		arg  string
		want bool
	}{
		"logos directory":     {arg: "l", want: true},
		"logos file is input": {arg: filepath.Join("l", "main.lgo"), want: false},
		"go directory":        {arg: "g", want: false},
		"go file":             {arg: filepath.Join("g", "main.go"), want: false},
		"missing path":        {arg: "nosuchdir", want: false},
		"logos walk":          {arg: "./l/...", want: true},
		"go walk":             {arg: "./g/...", want: false},
		"package single":      {arg: "example.com/l/lib", want: false},
		"at version":          {arg: "example.com/l/lib@v1.0.0", want: false},
		"all without scope":   {arg: "all", want: false},
		"standard library":    {arg: "std", want: false},
		"unrelated pattern":   {arg: "example.com/other/...", want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			// Each case needs its own scope: run from root except the
			// all/pattern cases, which need a module or workspace context.
			if _, ok := argTargetHoldsLogos(tc.arg); ok != tc.want {
				t.Errorf("argTargetHoldsLogos(%q) = %v, want %v", tc.arg, ok, tc.want)
			}
		})
	}
}

func TestScopeHoldsLogosWorkspace(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./g\n\t./l\n)\n")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(root)
	if !scopeHoldsLogos() {
		t.Errorf("scopeHoldsLogos() = false with a LoGOs workspace member, want true")
	}
	if !patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) = false from the workspace root, want true")
	}
	if !patternMeetsLogos("example.com/l/...") {
		t.Errorf("patternMeetsLogos(example.com/l/...) = false, want true")
	}
	if _, ok := argTargetHoldsLogos("all"); !ok {
		t.Errorf("argTargetHoldsLogos(all) = false with a LoGOs member, want true")
	}

	pure := t.TempDir()
	writeFile(t, filepath.Join(pure, "go.work"), "go 1.27\n\nuse ./g\n")
	writeGoModule(t, filepath.Join(pure, "g"), "example.com/g")
	t.Chdir(pure)
	if scopeHoldsLogos() {
		t.Errorf("scopeHoldsLogos() = true with no LoGOs member, want false")
	}
	if patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) = true with no LoGOs member, want false")
	}
}

func TestWorkspaceRootMemberPatternMeetsLogos(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t.\n\t./l\n)\n")
	writeGoModule(t, root, "example.com/root")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(root)
	if !patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) = false with the go.work directory as a member, want true")
	}
	if _, ok := argTargetHoldsLogos("all"); !ok {
		t.Errorf("argTargetHoldsLogos(all) = false with the go.work directory as a member, want true")
	}

	pure := t.TempDir()
	writeFile(t, filepath.Join(pure, "go.work"), "go 1.27\n\nuse (\n\t.\n\t./g\n)\n")
	writeGoModule(t, pure, "example.com/pure")
	writeGoModule(t, filepath.Join(pure, "g"), "example.com/g")
	t.Chdir(pure)
	if patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) = true with go-only members, want false")
	}
	if scopeHoldsLogos() {
		t.Errorf("scopeHoldsLogos() = true with go-only members, want false")
	}
}

func TestScopeIgnoredUnderGoworkOff(t *testing.T) {
	t.Setenv("GOWORK", "off")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./g\n\t./l\n)\n")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(root)
	// With the workspace off the members are invisible: no scope, so no
	// member union and no package-path mapping through the workspace.
	if scopeHoldsLogos() {
		t.Errorf("scopeHoldsLogos() = true with GOWORK=off, want false")
	}
	if _, ok := argTargetHoldsLogos("all"); ok {
		t.Errorf("argTargetHoldsLogos(all) = true with GOWORK=off, want false")
	}
	// An explicit local pattern still works: it names a directory.
	if !patternMeetsLogos("./l/...") {
		t.Errorf("patternMeetsLogos(./l/...) = false with GOWORK=off, want true")
	}
}

func TestInitOverlayFromArgsBad(t *testing.T) {
	saved := fsys.OverlayFile
	if initOverlayFromArgs([]string{"build", "-overlay=" + filepath.Join(t.TempDir(), "nosuch.json"), "."}, "build") {
		t.Errorf("initOverlayFromArgs with a bad overlay reported success")
	}
	if got := fsys.OverlayFile; got != saved {
		t.Errorf("initOverlayFromArgs with a bad overlay left OverlayFile = %q, want %q", got, saved)
	}
	if initOverlayFromArgs([]string{"build", "."}, "build") {
		t.Errorf("initOverlayFromArgs without -overlay reported success")
	}
	if got := fsys.OverlayFile; got != saved {
		t.Errorf("initOverlayFromArgs without -overlay left OverlayFile = %q, want %q", got, saved)
	}
}

func TestInitOverlayFromArgsStopsAtProgram(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "overlay.json"), `{"Replace": {}}`)
	t.Chdir(dir)
	defer func() {
		fsys.OverlayFile = ""
		fsys.ResetOverlay()
	}()
	// A build flag before the package still counts.
	fsys.OverlayFile = ""
	if !initOverlayFromArgs([]string{"-overlay", "overlay.json", "."}, "run") {
		t.Errorf("initOverlayFromArgs missed a build -overlay before the package")
	}
	fsys.ResetOverlay()
	fsys.OverlayFile = ""
	// A program argument after the package does not.
	if initOverlayFromArgs([]string{".", "-overlay=overlay.json"}, "run") {
		t.Errorf("initOverlayFromArgs took the program -overlay as a build overlay")
	}
	fsys.OverlayFile = ""
	// Test flags after -args belong to the test binary.
	if initOverlayFromArgs([]string{"test", "-args", "-overlay=overlay.json"}, "test") {
		t.Errorf("initOverlayFromArgs took the -args -overlay as a build overlay")
	}
	fsys.OverlayFile = ""
}

func TestInitOverlayFromArgsEmptyDisablesGoflags(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "overlay.json"), `{"Replace": {}}`)
	t.Chdir(dir)
	t.Setenv("GOFLAGS", "-overlay=overlay.json")
	defer func() {
		fsys.OverlayFile = ""
		fsys.ResetOverlay()
	}()
	// An explicit empty -overlay disables the overlay: the GOFLAGS
	// overlay must not come back through the fallback.
	fsys.OverlayFile = ""
	if initOverlayFromArgs([]string{"build", "-overlay=", "."}, "build") {
		t.Errorf("initOverlayFromArgs restored the GOFLAGS overlay past an explicit -overlay=")
	}
	if got := fsys.OverlayFile; got != "" {
		t.Errorf("initOverlayFromArgs left OverlayFile = %q past an explicit -overlay=, want empty", got)
	}
	fsys.ResetOverlay()
	fsys.OverlayFile = ""
	// Without the command-line flag the GOFLAGS overlay still applies.
	if !initOverlayFromArgs([]string{"build", "."}, "build") {
		t.Errorf("initOverlayFromArgs missed the GOFLAGS overlay without a command-line -overlay")
	}
	fsys.ResetOverlay()
	fsys.OverlayFile = ""
}

func TestFirstNonFlagArg(t *testing.T) {
	if got := firstNonFlagArg([]string{"-x", "lint", "./..."}); got != "lint" {
		t.Errorf("firstNonFlagArg = %q, want lint", got)
	}
	if got := firstNonFlagArg([]string{"-x"}); got != "" {
		t.Errorf("firstNonFlagArg = %q, want empty", got)
	}
}

func TestLateRelaunchGateFailure(t *testing.T) {
	g := newLateRelaunchGate()
	if !g.claim() {
		t.Fatal("first claim lost, want win")
	}
	if g.claim() {
		t.Error("second claim won, want loss")
	}
	waited := make(chan [2]int, 1)
	go func() {
		ok, code := g.await()
		if ok {
			code = -code - 1
		}
		waited <- [2]int{code, 0}
	}()
	g.finish(false, 0)
	if got := <-waited; got[0] != 0 {
		t.Errorf("await after failure = %d, want 0", got[0])
	}
}

func TestLateRelaunchGateSuccess(t *testing.T) {
	g := newLateRelaunchGate()
	if !g.claim() {
		t.Fatal("first claim lost, want win")
	}
	waited := make(chan int, 1)
	go func() {
		ok, code := g.await()
		if !ok {
			code = -1
		}
		waited <- code
	}()
	g.finish(true, 3)
	if got := <-waited; got != 3 {
		t.Errorf("await after success = %d, want 3", got)
	}
	// The exec path is not run here: os.Exit and process replacement have
	// no unit-test form. The script suite covers the child behavior.
}

func TestRunRelaunchCleanupOnce(t *testing.T) {
	old := RelaunchCleanup
	defer func() { RelaunchCleanup = old }()
	calls := 0
	RelaunchCleanup = func() { calls++ }
	runRelaunchCleanup()
	runRelaunchCleanup()
	if calls != 1 {
		t.Errorf("cleanup ran %d times, want 1", calls)
	}
	if RelaunchCleanup != nil {
		t.Errorf("RelaunchCleanup not cleared after running")
	}
}

func TestNamedLogosTargetFlagValues(t *testing.T) {
	root := t.TempDir()
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(filepath.Join(root, "l"))
	cases := map[string][]string{
		"run filter":        {"-run", "TestFoo"},
		"run filter equal":  {"-run=TestFoo"},
		"double dash run":   {"--run", "TestFoo"},
		"count":             {"-count", "1"},
		"timeout":           {"-timeout", "60s"},
		"bench":             {"-bench", "BenchmarkX"},
		"build p":           {"-p", "4"},
		"tags value":        {"-tags", "foo"},
		"ldflags value":     {"-ldflags", "-X main.x=1"},
		"list format":       {"-f", "{{.Dir}}"},
		"two flags":         {"-run", "TestFoo", "-count", "1"},
		"flag then package": {"-run", "TestFoo", "."},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			cmd := "test"
			if name == "build p" {
				cmd = "build"
			}
			if name == "list format" {
				cmd = "list"
			}
			if _, ok := namedLogosTarget(cmd, args); !ok {
				t.Errorf("namedLogosTarget(%q, %q) = false, want true", cmd, args)
			}
		})
	}
}

func TestNamedLogosTargetBareWordFallback(t *testing.T) {
	root := t.TempDir()
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(filepath.Join(root, "l"))
	// A bare word that resolves to nothing names no package: the
	// working-directory rule still applies.
	if _, ok := namedLogosTarget("test", []string{"TestFoo"}); !ok {
		t.Errorf("namedLogosTarget with an unresolving word = false, want true")
	}
	// A word that names a package suppresses the fallback: a Go file is
	// an input to the command, not a LoGOs trigger.
	writeFile(t, filepath.Join(root, "l", "main.go"), "package main\n")
	if _, ok := namedLogosTarget("test", []string{"main.go"}); ok {
		t.Errorf("namedLogosTarget with a Go file = true, want false")
	}
}

func TestNamedLogosTargetRunProgramArgs(t *testing.T) {
	root := t.TempDir()
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeLogosModule(t, filepath.Join(root, "g", "sub"), "example.com/g/sub")
	t.Chdir(filepath.Join(root, "g"))
	// Words after the run package are program arguments: ./sub must not
	// trigger through them when the package itself is pure Go.
	if _, ok := namedLogosTarget("run", []string{".", "./sub"}); ok {
		t.Errorf("namedLogosTarget(run . ./sub) = true, want false")
	}
}

func TestNamedLogosTargetModTidy(t *testing.T) {
	root := t.TempDir()
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	t.Chdir(filepath.Join(root, "g"))
	if _, ok := namedLogosTarget("mod", []string{"tidy"}); ok {
		t.Errorf("namedLogosTarget(mod tidy) in a pure module = true, want false")
	}
	if _, ok := namedLogosTarget("mod", []string{"-e", "tidy"}); ok {
		t.Errorf("namedLogosTarget(mod -e tidy) in a pure module = true, want false")
	}
}

func TestNamedLogosTargetModTidyScope(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/t\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmd", "app", "main.lgo"), "package main\n")
	t.Chdir(root)
	// `go mod tidy` loads "all": a LoGOs-only subpackage triggers even
	// when the word "tidy" names no package and the root holds no sources.
	if _, ok := namedLogosTarget("mod", []string{"tidy"}); !ok {
		t.Errorf("namedLogosTarget(mod tidy) with a LoGOs subpackage = false, want true")
	}
}

func TestExactModuleDir(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "m", "go.mod"), "module example.com/m\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "m", "lib", "lib.lgo"), "package lib\n")
	writeGoModule(t, filepath.Join(root, "m", "g"), "example.com/m/g")
	writeFile(t, filepath.Join(root, "m", "vendor", "v", "v.lgo"), "package v\n")
	t.Chdir(filepath.Join(root, "m"))
	cases := map[string]struct {
		arg  string
		want bool
	}{
		"root package":     {arg: "example.com/m", want: true},
		"logos subpackage": {arg: "example.com/m/lib", want: true},
		"nested module":    {arg: "example.com/m/g", want: false},
		"missing dir":      {arg: "example.com/m/nope", want: false},
		"other module":     {arg: "example.com/other/lib", want: false},
		"escape":           {arg: "example.com/m/../evil", want: false},
		"vendored":         {arg: "example.com/m/vendor/v", want: false},
		"version query":    {arg: "example.com/m/lib@v1.0.0", want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, got := exactModuleDir(tc.arg)
			if got != tc.want {
				t.Errorf("exactModuleDir(%q) = %v, want %v", tc.arg, got, tc.want)
			}
		})
	}
	if _, ok := argTargetHoldsLogos("example.com/m/lib"); !ok {
		t.Errorf("argTargetHoldsLogos(lib import path) = false, want true")
	}
	if _, ok := argTargetHoldsLogos("example.com/m"); ok {
		t.Errorf("argTargetHoldsLogos(root import path) = true, want false (no sources at root)")
	}
	if _, ok := namedLogosTarget("build", []string{"example.com/m/lib"}); !ok {
		t.Errorf("namedLogosTarget(build lib import path) = false, want true")
	}
}

func TestExactModuleDirGoPackageSuppressesFallback(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "auto")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./g\n\t./l\n)\n")
	// The working directory is LoGOs-only, but the command names a Go
	// package of another member: the exact mapping resolves it, so the
	// working-directory fallback must not fire.
	t.Chdir(filepath.Join(root, "l"))
	if _, ok := namedLogosTarget("build", []string{"example.com/g"}); ok {
		t.Errorf("namedLogosTarget(build Go import path) = true, want false")
	}
	if _, ok := namedLogosTarget("build", []string{"example.com/l"}); !ok {
		t.Errorf("namedLogosTarget(build LoGOs import path) = false, want true")
	}
}

func TestPatternPartialComponent(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/p\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmdtool", "c.lgo"), "package cmdtool\n")
	t.Chdir(root)
	// The wildcard starts inside a path component: ./cmd... names cmdtool
	// even though no cmd directory exists.
	if !patternMeetsLogos("./cmd...") {
		t.Errorf("patternMeetsLogos(./cmd...) = false, want true")
	}
	if patternMeetsLogos("./other...") {
		t.Errorf("patternMeetsLogos(./other...) = true, want false")
	}
}

func TestPatternSuffixFilters(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/s\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "services", "web", "cmd", "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "services", "experimental", "z.lgo"), "package experimental\n")
	t.Chdir(root)
	// The suffix after ... decides: only .../cmd directories count, so
	// the LoGOs sibling outside the suffix must not trigger.
	if patternMeetsLogos("./services/.../cmd") {
		t.Errorf("patternMeetsLogos(./services/.../cmd) = true, want false")
	}
	if !patternMeetsLogos("./services/...") {
		t.Errorf("patternMeetsLogos(./services/...) = false, want true")
	}
}

func TestPatternVendorExcluded(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/v\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmd", "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "vendor", "v", "u.lgo"), "package v\n")
	t.Chdir(root)
	if patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) with only vendored LoGOs = true, want false")
	}
	if scopeHoldsLogos() {
		t.Errorf("scopeHoldsLogos with only vendored LoGOs = true, want false")
	}
	// An explicitly named vendor pattern still walks: the LoGOs package
	// it names counts.
	if !patternMeetsLogos("./vendor/...") {
		t.Errorf("patternMeetsLogos(./vendor/...) = false, want true")
	}
}

func TestPatternIgnoreExcluded(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/i\n\ngo 1.27\n\nignore ./scratch\n")
	writeFile(t, filepath.Join(root, "cmd", "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "scratch", "s.lgo"), "package scratch\n")
	t.Chdir(root)
	if patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) with only ignored LoGOs = true, want false")
	}
	if scopeHoldsLogos() {
		t.Errorf("scopeHoldsLogos with only ignored LoGOs = true, want false")
	}
}

func TestPatternNestedModuleSkipped(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/n\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmd", "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "sub", "go.mod"), "module example.com/sub\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "sub", "pkg", "x.lgo"), "package pkg\n")
	t.Chdir(root)
	if patternMeetsLogos("./...") {
		t.Errorf("patternMeetsLogos(./...) with only nested LoGOs = true, want false")
	}
}

func TestImportPatternPrefix(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/m\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "foobar", "lib.lgo"), "package foobar\n")
	t.Chdir(root)
	// The ... need not start at a component boundary: the full pattern
	// decides, so example.com/m/foo... names foobar.
	if !patternMeetsLogos("example.com/m/foo...") {
		t.Errorf("patternMeetsLogos(example.com/m/foo...) = false, want true")
	}
	if patternMeetsLogos("example.com/other/...") {
		t.Errorf("patternMeetsLogos(example.com/other/...) = true, want false")
	}
}

func TestPatternTrailingSlashWorkspace(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./g\n\t./l\n)\n")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	t.Chdir(root)
	// A trailing slash must not break the workspace union.
	if !patternMeetsLogos("./.../") {
		t.Errorf("patternMeetsLogos(./.../) = false at an unmarked workspace root, want true")
	}
}

func TestWorkspaceWildcardKeepsPrefix(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./g\n\t./l\n)\n")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeFile(t, filepath.Join(root, "g", "cmd", "tool.go"), "package main\n")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	writeFile(t, filepath.Join(root, "l", "other", "o.lgo"), "package other\n")
	t.Chdir(root)
	// The union keeps the cmd prefix: no member holds LoGOs under one.
	if patternMeetsLogos("./cmd...") {
		t.Errorf("patternMeetsLogos(./cmd...) = true with no LoGOs under any cmd tree, want false")
	}
	if !patternMeetsLogos("./other...") {
		t.Errorf("patternMeetsLogos(./other...) = false with LoGOs under l/other, want true")
	}
}

func TestWorkspaceWildcardPartialComponent(t *testing.T) {
	t.Setenv("GOWORK", "auto")
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./g\n\t./l\n)\n")
	writeGoModule(t, filepath.Join(root, "g"), "example.com/g")
	writeLogosModule(t, filepath.Join(root, "l"), "example.com/l")
	writeFile(t, filepath.Join(root, "l", "cmdtool", "c.lgo"), "package cmdtool\n")
	t.Chdir(root)
	// The wildcard starts inside a path component: ./cmd... names the
	// member's cmdtool directory even though no member holds a cmd tree.
	if !patternMeetsLogos("./cmd...") {
		t.Errorf("patternMeetsLogos(./cmd...) = false with LoGOs under a member cmdtool, want true")
	}
	if patternMeetsLogos("./other...") {
		t.Errorf("patternMeetsLogos(./other...) = true with no other tree, want false")
	}
}

func TestWorkspaceWildcardFromParent(t *testing.T) {
	parent := t.TempDir()
	work := filepath.Join(parent, "ws", "go.work")
	t.Setenv("GOWORK", work)
	writeFile(t, work, "go 1.27\n\nuse (\n\t./app\n\t../wsx\n)\n")
	writeGoModule(t, filepath.Join(parent, "ws", "app"), "example.com/app")
	writeLogosModule(t, filepath.Join(parent, "wsx"), "example.com/wsx")
	t.Chdir(parent)
	if patternMeetsLogos("./ws/...") {
		t.Error("./ws/... matched the sibling wsx")
	}
	writeFile(t, filepath.Join(parent, "ws", "app", "cmdtool", "tool.lgo"), "package cmdtool\n")
	if !patternMeetsLogos("./ws/...") {
		t.Error("./ws/... missed app/cmdtool")
	}
	if patternMeetsLogos("./ws/cmd...") {
		t.Error("./ws/cmd... was rebased into app")
	}
}

func TestWorkspaceWildcardImplicitHiddenMember(t *testing.T) {
	for _, member := range []string{".hidden", "_private", "testdata", "apps/.hidden/lib", "apps/_private/lib", "apps/testdata/lib"} {
		t.Run(member, func(t *testing.T) {
			parent := t.TempDir()
			ws := filepath.Join(parent, "testdata", "ws")
			work := filepath.Join(ws, "go.work")
			t.Setenv("GOWORK", work)
			writeFile(t, work, "go 1.27\n\nuse ./app\nuse ./"+member+"\n")
			app := filepath.Join(ws, "app")
			writeGoModule(t, app, "example.com/app")
			writeLogosModule(t, filepath.Join(ws, member), "example.com/fixture")
			t.Chdir(parent)
			for _, prefix := range []string{"./testdata/ws/", filepath.ToSlash(ws) + "/"} {
				for _, wildcard := range []string{"...", "app...", "_...", "t..."} {
					if patternMeetsLogos(prefix + wildcard) {
						t.Errorf("%s matched implicit member %s", prefix+wildcard, member)
					}
				}
			}
			t.Chdir(ws)
			if patternMeetsLogos("./...") {
				t.Errorf("./... matched implicit member %s", member)
			}
			t.Chdir(app)
			if patternMeetsLogos("../...") {
				t.Errorf("../... matched implicit member %s", member)
			}
			writeFile(t, filepath.Join(app, "tool", "main.lgo"), "package tool\n")
			if !patternMeetsLogos("../...") {
				t.Error("../... missed app/tool beneath the explicit testdata ancestor")
			}
		})
	}
}

func TestWorkspaceWildcardEnclosingMember(t *testing.T) {
	for _, ancestor := range []string{"testdata", "_foo", ".hidden"} {
		t.Run(ancestor, func(t *testing.T) {
			root := t.TempDir()
			ws := filepath.Join(root, ancestor, "ws")
			work := filepath.Join(ws, "go.work")
			t.Setenv("GOWORK", work)
			writeFile(t, work, "go 1.27\n\nuse (\n\t../..\n\t./extra\n)\n")
			writeGoModule(t, root, "example.com/outer")
			writeGoModule(t, filepath.Join(ws, "extra"), "example.com/extra")
			writeFile(t, filepath.Join(ws, ancestor, "hidden.lgo"), "package hidden\n")
			t.Chdir(root)
			pattern := "./" + ancestor + "/ws/..."
			if patternMeetsLogos(pattern) {
				t.Errorf("%s matched an implicit ignored descendant", pattern)
			}
			writeFile(t, filepath.Join(ws, "tool", "tool.lgo"), "package tool\n")
			if !patternMeetsLogos(pattern) {
				t.Errorf("%s missed the enclosing member's tool", pattern)
			}
		})
	}
}

func TestWorkspaceWildcardVendorMember(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "ws")
	work := filepath.Join(ws, "go.work")
	t.Setenv("GOWORK", work)
	writeFile(t, work, "go 1.27\n\nuse (\n\t./viewer\n\t./vendor\n\t./vendor/nested\n)\n")
	writeGoModule(t, filepath.Join(ws, "viewer"), "example.com/viewer")
	writeFile(t, filepath.Join(ws, "vendor", "go.mod"), "module example.com/tools\n\ngo 1.27\n")
	writeFile(t, filepath.Join(ws, "vendor", "tool", "tool.lgo"), "package tool\n")
	writeLogosModule(t, filepath.Join(ws, "vendor", "nested"), "example.com/nested")
	t.Chdir(parent)
	for _, prefix := range []string{"./ws/", filepath.ToSlash(ws) + "/"} {
		for _, pattern := range []string{"...", "v...", "v.../tool", "v.../nested"} {
			if patternMeetsLogos(prefix + pattern) {
				t.Errorf("%s matched a package beneath vendor", prefix+pattern)
			}
		}
		for _, pattern := range []string{"vendor/...", "vendor/tool/..."} {
			if !patternMeetsLogos(prefix + pattern) {
				t.Errorf("%s missed the explicitly named vendor subtree", prefix+pattern)
			}
		}
	}
	writeFile(t, filepath.Join(ws, "viewer", "tool", "tool.lgo"), "package tool\n")
	if !patternMeetsLogos("./ws/v.../tool") {
		t.Error("partial wildcard missed viewer/tool")
	}
}

func TestParentWildcardMeetsLogos(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/w\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "sub", "sub.lgo"), "package sub\n")
	t.Chdir(filepath.Join(root, "sub"))
	// The current directory matches as ../sub, not as ., for ../....
	if !patternMeetsLogos("../...") {
		t.Errorf("patternMeetsLogos(../...) = false from a LoGOs subpackage, want true")
	}
}

func TestInitOverlayFromArgsRunValues(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "overlay.json"), `{"Replace": {}}`)
	t.Chdir(dir)
	defer func() {
		fsys.OverlayFile = ""
		fsys.ResetOverlay()
	}()
	// A flag value before -overlay is not the package: the scan skips it.
	fsys.OverlayFile = ""
	if !initOverlayFromArgs([]string{"-tags", "foo", "-overlay", "overlay.json", "."}, "run") {
		t.Errorf("initOverlayFromArgs missed a build -overlay after a flag value")
	}
	fsys.ResetOverlay()
	fsys.OverlayFile = ""
	// An -overlay at or after the package belongs to the program.
	if initOverlayFromArgs([]string{".", "-overlay=overlay.json"}, "run") {
		t.Errorf("initOverlayFromArgs took the program -overlay as a build overlay")
	}
	fsys.OverlayFile = ""
}

func TestInitOverlayFromArgsGoflags(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "overlay.json"), `{"Replace": {}}`)
	t.Chdir(dir)
	t.Setenv("GOFLAGS", "-overlay=overlay.json")
	defer func() {
		fsys.OverlayFile = ""
		fsys.ResetOverlay()
	}()
	// An -overlay in GOFLAGS applies when the command line names none.
	fsys.OverlayFile = ""
	if !initOverlayFromArgs([]string{"."}, "run") {
		t.Errorf("initOverlayFromArgs missed the -overlay from GOFLAGS")
	}
	fsys.ResetOverlay()
	fsys.OverlayFile = ""
}

func TestNamedLogosTargetRunOptValue(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/m\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "cmd", "app", "main.lgo"), "package main\n")
	t.Chdir(root)
	// -O takes a value, so 1 is not the run package.
	if _, ok := namedLogosTarget("run", []string{"-O", "1", "./cmd/app"}); !ok {
		t.Errorf("namedLogosTarget(run -O 1 ./cmd/app) = false, want true")
	}
}

func TestNamedLogosTargetStdlibSuppressesFallback(t *testing.T) {
	root := t.TempDir()
	writeLogosModule(t, root, "example.com/s")
	t.Chdir(root)
	// fmt names the standard library, not an empty target: no fallback.
	if _, ok := namedLogosTarget("build", []string{"fmt"}); ok {
		t.Errorf("namedLogosTarget(build fmt) = true in a LoGOs dir, want false")
	}
}

func TestNamedLogosTargetModVendorScope(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/t\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmd", "app", "main.lgo"), "package main\n")
	t.Chdir(root)
	// `go mod vendor` loads "all" like `go mod tidy` does.
	if _, ok := namedLogosTarget("mod", []string{"vendor"}); !ok {
		t.Errorf("namedLogosTarget(mod vendor) with a LoGOs subpackage = false, want true")
	}

	pure := t.TempDir()
	writeGoModule(t, pure, "example.com/p")
	t.Chdir(pure)
	if _, ok := namedLogosTarget("mod", []string{"vendor"}); ok {
		t.Errorf("namedLogosTarget(mod vendor) in a pure module = true, want false")
	}
}

func TestExactModuleDirOverlappingPrefersGo(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GOWORK", "auto")
	writeFile(t, filepath.Join(root, "go.work"), "go 1.27\n\nuse (\n\t./a\n\t./b\n)\n")
	writeFile(t, filepath.Join(root, "a", "go.mod"), "module example.com/a\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "a", "x", "x.lgo"), "package x\n")
	writeFile(t, filepath.Join(root, "b", "go.mod"), "module example.com/a/x\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "b", "main.go"), "package main\n")
	t.Chdir(root)
	// Both members map example.com/a/x; the Go provider wins, so the
	// LoGOs directory must not trigger a relaunch.
	if _, ok := namedLogosTarget("build", []string{"example.com/a/x"}); ok {
		t.Errorf("namedLogosTarget(build example.com/a/x) = true with a Go provider, want false")
	}
}

func TestWindowsBackslashLocalPattern(t *testing.T) {
	root := t.TempDir()
	writeLogosModule(t, root, "example.com/m")
	t.Chdir(root)
	// On Windows backslashes separate a relative pattern; CleanPatterns
	// normalizes them before package discovery does.
	if !isLocalPattern(`.\...`) {
		t.Errorf(`isLocalPattern(.\...) = false, want true`)
	}
	if !patternMeetsLogos(`.\...`) {
		t.Errorf(`patternMeetsLogos(.\...) = false, want true`)
	}
}

func TestPatternExplicitVendorImport(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/v\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmd", "main.go"), "package main\n")
	writeFile(t, filepath.Join(root, "vendor", "v", "u.lgo"), "package v\n")
	t.Chdir(root)
	// An explicitly named vendor path counts, mirroring MatchPattern.
	if !patternMeetsLogos("example.com/v/vendor/...") {
		t.Errorf("patternMeetsLogos(example.com/v/vendor/...) = false, want true")
	}
}

func TestLocalPatternPrunesUnrelated(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/p\n\ngo 1.27\n")
	writeFile(t, filepath.Join(root, "cmd", "tool.lgo"), "package cmd\n")
	writeFile(t, filepath.Join(root, "other", "o.lgo"), "package other\n")
	t.Chdir(root)
	// The walk prunes the subtree the pattern cannot match; only the
	// full pattern decides.
	if !patternMeetsLogos("./cmd...") {
		t.Errorf("patternMeetsLogos(./cmd...) = false, want true")
	}
}

func TestMemberPatternRest(t *testing.T) {
	cases := []struct {
		name, patternDir, root, pre, rest string
		ok                                bool
	}{
		{"dot partial", "/elsewhere", "/w/l", "./cmd", "cmd", true},
		{"dot slash", "/elsewhere", "/w/l", "./cmd/", "cmd", true},
		{"dot nested", "/elsewhere", "/w/l", "./a/b/", "a/b", true},
		{"dot nested partial", "/elsewhere", "/w/l", "./a/b", "a/b", true},
		{"dot root", "/elsewhere", "/w/l", "./", "", true},
		{"bare", "/elsewhere", "/w/l", "", "", true},
		{"dot climb back", "/elsewhere", "/w/l", "./a/../", "", true},
		{"parent covers member", "/w", "/w/l", "../", "", true},
		{"dot parent covers member", "/w", "/w/l", "./../", "", true},
		{"parent excludes sibling tree", "/w", "/wx/l", "../", "", false},
		{"dot climbs out", "/w", "/w/l", "./a/../../", "", true},
		{"parent partial extends member", "/w", "/w/cmdtool", "../cmd", "", true},
		{"parent partial excludes member", "/w", "/w/l", "../cmd", "", false},
		{"parent into member", "/w/l/cmd", "/w/l", "../l/cmd/", "cmd/", true},
		{"absolute covers member", "/w", "/w/l", "/w/", "", true},
		{"absolute trailing patternDir", "/w/", "/w/l", "/w/", "", true},
		{"absolute into member", "/w/l/cmd", "/w/l", "/w/l/cmd/", "cmd/", true},
		{"absolute excludes sibling", "/w", "/wx/l", "/w/", "", false},
		{"posix root", "/", "/w/l", "/", "", true},
		{"posix root member", "/w", "/", "/w/", "w/", true},
		{"share root", "//server/share", "//server/share/ws/app", "//server/share/", "", true},
		{"share root other share", "//server/share", "//server/other/ws/app", "//server/share/", "", false},
		{"share workspace", "//server/share/ws", "//server/share/ws/app", "//server/share/ws/", "", true},
		{"share workspace sibling", "//server/share/ws", "//server/share/wsx/app", "//server/share/ws/", "", false},
		{"share workspace other share", "//server/share/ws", "//server/other/ws/app", "//server/share/ws/", "", false},
		{"share partial", "//server/share", "//server/share/wsx/app", "//server/share/ws", "", true},
		{"share member subpath", "//server/share/ws/app/cmd", "//server/share/ws/app", "//server/share/ws/app/cmd/", "cmd/", true},
		{"share parent", "//server/share/ws", "//server/share/ws/app", "../", "", true},
		{"share parent sibling", "//server/share/ws", "//server/share/wsx/app", "../", "", false},
	}
	for _, c := range cases {
		rest, ok := MemberPatternRest(c.patternDir, filepath.FromSlash(c.root), c.pre)
		if rest != c.rest || ok != c.ok {
			t.Errorf("%s: MemberPatternRest(%q, %q, %q) = %q, %v, want %q, %v", c.name, c.patternDir, c.root, c.pre, rest, ok, c.rest, c.ok)
		}
	}
}

func TestWorkspaceMemberRestSlashKeys(t *testing.T) {
	cases := []struct {
		dir, key, rest string
		ok             bool
	}{
		{"/", "/", "", true},
		{"/", "/w/l", "", true},
		{"/w/l/cmd", "/", "w/l/cmd", true},
		{"C:/", "C:/ws", "", true},
		{"C:/ws/app/", "C:/", "ws/app/", true},
		{"C:/ws", "D:/ws", "", false},
		{"C:/ws/", "C:/ws/app", "", true},
		{"C:/ws/", "C:/wsx/app", "", false},
		{"/w/l/cmd", "/w/l/", "cmd", true},
		{"/w/l/", "/w/l", "", true},
		{"/w/l/cmd/", "/w/l", "cmd/", true},
		{"/w/lx/", "/w/l", "", false},
		{"//server/share/ws/", "//server/share/ws/app", "", true},
		{"//server/share/ws/", "//server/other/ws/app", "", false},
	}
	for _, c := range cases {
		rest, ok := WorkspaceMemberRest(c.dir, c.key)
		if rest != c.rest || ok != c.ok {
			t.Errorf("WorkspaceMemberRest(%q, %q) = %q, %v, want %q, %v", c.dir, c.key, rest, ok, c.rest, c.ok)
		}
	}
}

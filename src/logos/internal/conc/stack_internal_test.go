// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package conc

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
)

const stackDump = `goroutine 71 [running]:
main.busy(...)
	/home/dev/jobs/busy.lgo:9 +0x1d
created by main.main in goroutine 1
	/home/dev/jobs/main.lgo:40 +0x5a

goroutine 7 [chan receive, 2 minutes]:
runtime.gopark(0x0?, 0x0?, 0x0?, 0x0?, 0x0?)
	/usr/lib/logos/src/runtime/proc.go:461 +0xce
runtime.chanrecv(0xc000022070, 0x0, 0x1)
	/usr/lib/logos/src/runtime/chan.go:667 +0x445
example.com/jobs/queue.(*Queue).Next(...)
	/home/dev/jobs/queue/queue.lgo:31
main.worker({0x4f2a38?, 0xc000012230?})
	/home/dev/jobs/main.lgo:22 +0x45
logos/rt.monitored.func1({0x4f2a38, 0xc000012230})
	/usr/lib/logos/src/logos/rt/group_conc_runtime.go:34 +0x8b
created by logos/rt.(*Group).Go in goroutine 1
	/usr/lib/logos/src/logos/rt/group.go:78 +0x12

goroutine 9 [sleep]:
time.Sleep(0x3b9aca00)
	/usr/lib/logos/src/runtime/time.go:363 +0x165
created by main.main in goroutine 1
	/home/dev/jobs/main.lgo:41 +0x6c
`

func TestStacksOfReadsEachGoroutineOfADump(t *testing.T) {
	outside := func(file string) bool { return !strings.HasPrefix(file, "/usr/lib/logos/src/") }
	nothing := func(string) bool { return false }
	none := position{}
	tests := []struct {
		name      string
		id        uint64
		written   func(string) bool
		state     string
		innermost position
	}{
		{"an inlined frame of the user below two runtime frames", 7, outside, "chan receive", position{file: "/home/dev/jobs/queue/queue.lgo", line: 31}},
		{"the first goroutine of the dump, whose id starts another id", 71, outside, "running", position{file: "/home/dev/jobs/busy.lgo", line: 9}},
		{"toolchain frames only; the frame that started it is not a frame of it", 9, outside, "sleep", none},
		{"a binary that records no source directory", 7, nothing, "chan receive", none},
	}
	for _, tt := range tests {
		found := false
		for stack := range stacksOf(stackDump) {
			if stack.id != tt.id {
				continue
			}
			found = true
			if innermost, _ := stack.innermost(tt.written); stack.state != tt.state || innermost != tt.innermost {
				t.Errorf("%s: got state %q innermost %+v; want state %q innermost %+v", tt.name, stack.state, innermost, tt.state, tt.innermost)
			}
		}
		if !found {
			t.Errorf("%s: the dump gave no goroutine %d", tt.name, tt.id)
		}
	}
	ids := 0
	for range stacksOf(stackDump) {
		ids++
	}
	if ids != 3 {
		t.Errorf("the dump gave %d goroutines, want 3", ids)
	}
}

func leakWitnessModulePath(t *testing.T) string {
	t.Helper()
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		t.Fatal("the test binary records no build information; cannot name its main module")
	}
	if info.Main.Path != "" {
		return info.Main.Path
	}
	if pkg, ok := strings.CutSuffix(info.Path, ".test"); ok && pkg != "" {
		return pkg
	}
	t.Fatalf("the test binary records no main module (Main=%+v) and no test main package path (Path=%q)", info.Main, info.Path)
	return ""
}

func leakWitnessClassifier(t *testing.T, prefix string) sourceClassifier {
	t.Helper()
	if prefix != "" {
		return sourceClassifier{prefix: prefix}
	}
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		t.Fatal("the test binary records no build information; cannot construct its source classifier")
	}
	return sourceClassifier{sources: sourcesOfBuildInfo(info)}
}

func leakWitnessSitePC() uintptr {
	pc, _, _, _ := runtime.Caller(1)
	return pc
}

func TestTrimpathOutsideToolchainAdmitsMainModuleFiles(t *testing.T) {
	classifier := leakWitnessClassifier(t, "")
	module := leakWitnessModulePath(t)
	tests := []struct {
		name string
		file string
		want bool
	}{
		{"main package file", module + "/main.go", true},
		{"nested package file", module + "/internal/queue/next.go", true},
		{"prefix sibling module", module + "2/queue/queue.go", false},
		{"hyphen prefix sibling module", module + "-other/main.go", false},
		{"dependency module", "dep.example.com/lib@v1.2.3/lib.go", false},
		{"runtime file", "runtime/proc.go", false},
		{"toolchain package file", "logos/rt/group.go", false},
	}
	for _, tt := range tests {
		if classifier.written(tt.file) != tt.want {
			t.Errorf("%s: written(%q) = %v, want %v: a -trimpath build records no source directory, but files in the main module still count as written by the user", tt.name, tt.file, !tt.want, tt.want)
		}
	}
}

func TestTrimpathChildFindingAttributesMainModuleFrames(t *testing.T) {
	classifier := leakWitnessClassifier(t, "")
	sitePC := leakWitnessSitePC()
	site := at(sitePC, "the group started this child here")
	module := leakWitnessModulePath(t)
	dump := `goroutine 7 [chan receive, 2 minutes]:
runtime.gopark(0x0?, 0x0?, 0x0?, 0x0?, 0x0?)
	runtime/proc.go:461 +0xce
dep.example.com/lib.Block(...)
	dep.example.com/lib@v1.2.3/lib.go:31 +0x45
main.worker(...)
	` + module + `/main.go:22 +0x45
`
	f := stalledChild{goroutine: 7, site: sitePC}.finding(dump, classifier.written)
	if f.rule != "conc::group_child_stalled" {
		t.Errorf("rule = %q, want conc::group_child_stalled", f.rule)
	}
	if len(f.positions) != 2 {
		t.Fatalf("positions = %+v, want the innermost main-module frame and the spawn site %+v", f.positions, site)
	}
	innermost := f.positions[0]
	if innermost.file != module+"/main.go" || innermost.line != 22 {
		t.Errorf("positions[0] = %+v, want innermost main-module frame %s/main.go:22; the dependency frame above it is skipped", innermost, module)
	}
	if !strings.Contains(innermost.role, "chan receive") {
		t.Errorf("positions[0].role = %q, want a role describing the goroutine state \"chan receive\"", innermost.role)
	}
	if f.positions[1] != site {
		t.Errorf("positions[1] = %+v, want the spawn site %+v second", f.positions[1], site)
	}
}

func TestTrimpathChildFindingWithoutAMainModuleFrameKeepsOnlyTheSpawnSite(t *testing.T) {
	classifier := leakWitnessClassifier(t, "")
	sitePC := leakWitnessSitePC()
	site := at(sitePC, "the group started this child here")
	module := leakWitnessModulePath(t)
	dump := `goroutine 7 [chan receive, 2 minutes]:
runtime.gopark(0x0?, 0x0?, 0x0?, 0x0?, 0x0?)
	runtime/proc.go:461 +0xce
dep.example.com/lib.Block(...)
	dep.example.com/lib@v1.2.3/lib.go:31 +0x45
queue.Next(...)
	` + module + `2/queue/queue.go:31 +0x45
`
	f := stalledChild{goroutine: 7, site: sitePC}.finding(dump, classifier.written)
	if f.rule != "conc::group_child_stalled" {
		t.Errorf("rule = %q, want conc::group_child_stalled", f.rule)
	}
	if len(f.positions) != 1 || f.positions[0] != site {
		t.Errorf("positions = %+v, want only the spawn site %+v: dependency and prefix-sibling frames are not main-module frames", f.positions, site)
	}
}

func leakWitnessStack(t *testing.T) []uintptr {
	t.Helper()
	var pcs []uintptr
	leakWitnessMain(&pcs)
	if len(pcs) < 4 {
		t.Fatalf("got %d PCs, want the witness frames", len(pcs))
	}
	return pcs[:4]
}

func TestLeakSitesClassifiesTrimmedAndRecordedFrames(t *testing.T) {
	pcs := leakWitnessStack(t)
	var stack strings.Builder
	for i, pc := range pcs {
		if i > 0 {
			stack.WriteByte(' ')
		}
		fmt.Fprintf(&stack, "0x%x", pc)
	}
	stackText := stack.String()
	entry := func(pc uintptr) (file string, line int) {
		t.Helper()
		fn := runtime.FuncForPC(pc)
		if fn == nil {
			t.Fatalf("no function for PC %#x", pc)
		}
		file, line = fn.FileLine(fn.Entry())
		return file, line
	}
	waitFile, waitLine := entry(pcs[2])
	startFile, startLine := entry(pcs[3])

	t.Run("trimmed", func(t *testing.T) {
		classifier := leakWitnessClassifier(t, "")
		sites, found := (leakWatch{written: classifier.written}).leakSites(stackText)
		if found || sites != (leakSites{}) {
			t.Errorf("leakSites = %+v, %v; want no position: a -trimpath build records no source directory, so no frame is the user's", sites, found)
		}
	})
	t.Run("recorded prefix", func(t *testing.T) {
		classifier := leakWitnessClassifier(t, "/usr/lib/logos/src/")
		sites, found := (leakWatch{written: classifier.written}).leakSites(stackText)
		if !found {
			t.Fatalf("leakSites(%q) found no user frame", stackText)
		}
		wantWait := position{file: waitFile, line: waitLine, role: "the goroutine waits here, in " + runtime.FuncForPC(pcs[1]).Name()}
		if sites[0] != wantWait {
			t.Errorf("wait position = %+v, want %+v", sites[0], wantWait)
		}
		wantStart := position{file: startFile, line: startLine, role: "the goroutine runs the function that starts here"}
		if sites[1] != wantStart {
			t.Errorf("origin position = %+v, want %+v", sites[1], wantStart)
		}
	})
	if sites, found := (leakWatch{written: outsideToolchain}).leakSites("not-a-pc"); found || sites != (leakSites{}) {
		t.Errorf("leakSites of a malformed stack = %+v, %v; want no position", sites, found)
	}
}

//go:noinline
//line /usr/lib/logos/src/runtime/proc.go:461
func leakWitnessRuntime(pcs *[]uintptr) {
	var buf [8]uintptr
	n := runtime.Callers(1, buf[:])
	*pcs = append((*pcs)[:0], buf[:n]...)
}

//go:noinline
//line /usr/lib/logos/src/runtime/proc.go:461
func leakWitnessToolchain(pcs *[]uintptr) { leakWitnessRuntime(pcs) }

//go:noinline
//line /home/dev/jobs/queue/queue.go:31
func leakWitnessWait(pcs *[]uintptr) { leakWitnessToolchain(pcs) }

//go:noinline
//line /home/dev/jobs/main.go:22
func leakWitnessMain(pcs *[]uintptr) { leakWitnessWait(pcs) }

func TestModuleOfBuildInfo(t *testing.T) {
	tests := []struct {
		name string
		info *debug.BuildInfo
		want string
	}{
		{"no build information", nil, ""},
		{"main module takes precedence over the package path", &debug.BuildInfo{Path: "example.com/other.test", Main: debug.Module{Path: "example.com/jobs"}}, "example.com/jobs"},
		{"test package path without a main module", &debug.BuildInfo{Path: "example.com/jobs.test"}, "example.com/jobs"},
		{"main module without a package path", &debug.BuildInfo{Main: debug.Module{Path: "example.com/jobs"}}, "example.com/jobs"},
		{"no module or package path", &debug.BuildInfo{}, ""},
	}
	for _, tt := range tests {
		if got := moduleOfBuildInfo(tt.info); got != tt.want {
			t.Errorf("%s: moduleOfBuildInfo(%+v) = %q, want %q", tt.name, tt.info, got, tt.want)
		}
	}
}

func TestInModuleAdmitsOnlyExecutableModuleFiles(t *testing.T) {
	module := leakWitnessModulePath(t)
	tests := []struct {
		name   string
		file   string
		module string
		want   bool
	}{
		{"main package file", module + "/main.go", module, true},
		{"at sign in file name", module + "/pkg/worker@debug.go", module, true},
		{"at sign in versioned file name", module + "@v1.2.3/pkg/worker@debug.go", module, true},
		{"at sign in version", module + "@v1@debug/pkg/worker.go", module, false},
		{"nested package file", module + "/internal/queue/next.go", module, true},
		{"prefix sibling module", module + "2/queue/queue.go", module, false},
		{"hyphen prefix sibling module", module + "-other/main.go", module, false},
		{"dependency module", "dep.example.com/lib@v1.2.3/lib.go", module, false},
		{"runtime file", "runtime/proc.go", module, false},
		{"toolchain package file", "logos/rt/group.go", module, false},
		{"the module path itself is not a file in it", module, module, false},
		{"no module admits no file", module + "/main.go", "", false},
	}
	for _, tt := range tests {
		if inModule(tt.file, tt.module) != tt.want {
			t.Errorf("%s: inModule(%q, %q) = %v, want %v: only files belonging to the executable module are in it", tt.name, tt.file, tt.module, !tt.want, tt.want)
		}
	}
}

func TestTrimmedSourceOwnership(t *testing.T) {
	const main = "example.com/jobs"
	s := sourcesOfBuildInfo(&debug.BuildInfo{
		Main: debug.Module{Path: main, Version: "v1.2.3"},
		Deps: []*debug.Module{{Path: main + "/plugin", Version: "v1.2.3"}},
	})
	for file, want := range map[string]bool{
		main + "@v1.2.3/cmd/main.go":     true,
		main + "/plugin@v1.2.3/block.go": false,
		main + "/plugin/block.go":        true,
		main + "/plugins/block.go":       true,
		main + "2@v1.2.3/main.go":        false,
	} {
		if s.owns(file) != want {
			t.Errorf("ownership of %q: want %t", file, want)
		}
	}
	pkg := sourcesOfBuildInfo(&debug.BuildInfo{Path: main})
	if !pkg.owns(main+"/main.go") || pkg.owns(main+"/plugin/block.go") || pkg.owns(main+"2/main.go") || pkg.owns("runtime/proc.go") {
		t.Error("without module metadata only files directly in the executable package should count")
	}
}

func TestTrimmedVersionedNestedDependencyAcceptsBareLocalSubpackage(t *testing.T) {
	const main = "example.com/jobs"
	s := sourcesOfBuildInfo(&debug.BuildInfo{
		Main: debug.Module{Path: main, Version: "(devel)"},
		Deps: []*debug.Module{{Path: main + "/plugin", Version: "v1.2.3"}},
	})
	if !s.owns(main + "/plugin/local/block.go") {
		t.Error("owns(example.com/jobs/plugin/local/block.go) = false, want true: a bare file under a (devel) main module is a main-module file when the nested dependency is versioned, since its files carry the @v1.2.3 form")
	}
	if s.owns(main + "/plugin@v1.2.3/local/block.go") {
		t.Error("owns(example.com/jobs/plugin@v1.2.3/local/block.go) = true, want false: a versioned nested dependency file is not a main-module file")
	}
}

func TestTrimmedUnversionedNestedDependencyRejectsBareLocalSubpackage(t *testing.T) {
	const main = "example.com/jobs"
	s := sourcesOfBuildInfo(&debug.BuildInfo{
		Main: debug.Module{Path: main, Version: "(devel)"},
		Deps: []*debug.Module{{Path: main + "/plugin", Version: ""}},
	})
	if s.owns(main + "/plugin/local/block.go") {
		t.Error("owns(example.com/jobs/plugin/local/block.go) = true, want false: a bare file under an unversioned local nested dependency belongs to that dependency, not the main module")
	}
}

func TestTrimmedDotlessMainModuleOwnsPackagesOutsideMainPackage(t *testing.T) {
	s := sourcesOfBuildInfo(&debug.BuildInfo{
		Path: "jobs/cmd/app",
		Main: debug.Module{Path: "jobs", Version: "(devel)"},
	})
	if !s.owns("jobs/cmd/app/main.go") {
		t.Error("owns(jobs/cmd/app/main.go) = false, want true: a dotless module's main package is the user's")
	}
	if !s.owns("jobs/internal/queue/queue.go") {
		t.Error("owns(jobs/internal/queue/queue.go) = false, want true: a dotless module's library packages outside the main package are the user's")
	}
}

func TestTrimmedReplacedDependency(t *testing.T) {
	const main = "example.com/jobs"
	tests := []struct {
		name    string
		replace *debug.Module
	}{
		{"local filesystem replacement", &debug.Module{Path: "./plugin"}},
		{"different path/version replacement", &debug.Module{Path: "example.com/other/plugin", Version: "v9.9.9"}},
		{"same path different version replacement", &debug.Module{Path: main + "/plugin", Version: "v9.9.9"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := sourcesOfBuildInfo(&debug.BuildInfo{
				Main: debug.Module{Path: main, Version: "(devel)"},
				Deps: []*debug.Module{{Path: main + "/plugin", Version: "v1.2.3", Replace: tt.replace}},
			})
			if s.owns(main + "/plugin@v1.2.3/block.go") {
				t.Error("owns(example.com/jobs/plugin@v1.2.3/block.go) = true, want false: a replaced dependency's file is not a main-module file, since the compiler records the original path@version")
			}
			if !s.owns(main + "/plugin/block.go") {
				t.Error("owns(example.com/jobs/plugin/block.go) = false, want true: the bare form of a replaced versioned dependency's path is a main-module file, since its files carry the @v1.2.3 form")
			}
			if !s.owns(main + "/main.go") {
				t.Error("owns(example.com/jobs/main.go) = false, want true: a bare main package file is a main-module file")
			}
			if !s.owns(main + "/plugins/block.go") {
				t.Error("owns(example.com/jobs/plugins/block.go) = false, want true: a similarly named sibling package is a main-module file")
			}
			if !s.owns(main + "/queue/block.go") {
				t.Error("owns(example.com/jobs/queue/block.go) = false, want true: a distinct sibling package is a main-module file")
			}
		})
	}
}

// TestTrimmedStandardFrameInDotlessModule covers a dotless main module
// named sync, whose trimmed paths overlap the standard library sync
// package. The child finding must use the frames in the dump: the
// standard sync.(*WaitGroup).Wait frame at sync/waitgroup.go:206 is not
// a frame the user wrote, so the finding identifies main.worker at
// sync/cmd/app/main.go:22 instead.
func TestTrimmedStandardFrameInDotlessModule(t *testing.T) {
	info := &debug.BuildInfo{
		Path: "sync/cmd/app",
		Main: debug.Module{Path: "sync", Version: "(devel)"},
	}
	classifier := sourceClassifier{sources: sourcesOfBuildInfo(info)}
	sitePC := leakWitnessSitePC()
	site := at(sitePC, "the group started this child here")

	t.Run("standard sync frame is skipped to the main package frame", func(t *testing.T) {
		dump := `goroutine 7 [sync.WaitGroup.Wait, 2 minutes]:
sync.(*WaitGroup).Wait(...)
	sync/waitgroup.go:206 +0x45
main.worker(...)
	sync/cmd/app/main.go:22 +0x45
`
		f := stalledChild{goroutine: 7, site: sitePC}.finding(dump, classifier.written)
		if f.rule != "conc::group_child_stalled" {
			t.Errorf("rule = %q, want conc::group_child_stalled", f.rule)
		}
		if len(f.positions) != 2 {
			t.Fatalf("positions = %+v, want sync/cmd/app/main.go:22 and the spawn site %+v", f.positions, site)
		}
		if f.positions[0].file != "sync/cmd/app/main.go" || f.positions[0].line != 22 {
			t.Errorf("positions[0] = %+v, want sync/cmd/app/main.go:22: sync.(*WaitGroup).Wait at sync/waitgroup.go:206 is a standard library frame, so the finding must skip it to main.worker instead of reporting the standard library frame", f.positions[0])
		}
		if !strings.Contains(f.positions[0].role, "sync.WaitGroup.Wait") {
			t.Errorf("positions[0].role = %q, want a role describing the goroutine state \"sync.WaitGroup.Wait\"", f.positions[0].role)
		}
		if f.positions[1] != site {
			t.Errorf("positions[1] = %+v, want the spawn site %+v second", f.positions[1], site)
		}
	})

	t.Run("internal queue subpackage of the dotless sync module is still the user's frame", func(t *testing.T) {
		dump := `goroutine 7 [chan receive, 2 minutes]:
sync/internal/queue.(*Queue).Next(...)
	sync/internal/queue/queue.go:31 +0x45
main.worker(...)
	sync/cmd/app/main.go:22 +0x45
`
		f := stalledChild{goroutine: 7, site: sitePC}.finding(dump, classifier.written)
		if len(f.positions) != 2 {
			t.Fatalf("positions = %+v, want sync/internal/queue/queue.go:31 and the spawn site %+v", f.positions, site)
		}
		if f.positions[0].file != "sync/internal/queue/queue.go" || f.positions[0].line != 31 {
			t.Errorf("positions[0] = %+v, want sync/internal/queue/queue.go:31: a subpackage of the dotless sync module outside the main package is still written by the user", f.positions[0])
		}
		if f.positions[1] != site {
			t.Errorf("positions[1] = %+v, want the spawn site %+v second", f.positions[1], site)
		}
	})

	jobsDump := `goroutine 7 [chan receive, 2 minutes]:
main.worker(...)
	jobs/main.go:22 +0x45
`

	t.Run("unrelated dotless jobs frame is not in the sync module", func(t *testing.T) {
		f := stalledChild{goroutine: 7, site: sitePC}.finding(jobsDump, classifier.written)
		if len(f.positions) != 1 || f.positions[0] != site {
			t.Errorf("positions = %+v, want only the spawn site %+v: main.worker at jobs/main.go is not a file in the sync module", f.positions, site)
		}
	})

	t.Run("dotless jobs module still owns jobs/main.go", func(t *testing.T) {
		jobsInfo := &debug.BuildInfo{
			Path: "jobs/cmd/app",
			Main: debug.Module{Path: "jobs", Version: "(devel)"},
		}
		jobsClassifier := sourceClassifier{sources: sourcesOfBuildInfo(jobsInfo)}
		f := stalledChild{goroutine: 7, site: sitePC}.finding(jobsDump, jobsClassifier.written)
		if len(f.positions) != 2 {
			t.Fatalf("positions = %+v, want jobs/main.go:22 and the spawn site %+v", f.positions, site)
		}
		if f.positions[0].file != "jobs/main.go" || f.positions[0].line != 22 {
			t.Errorf("positions[0] = %+v, want jobs/main.go:22: a dotless jobs module still owns its main package file", f.positions[0])
		}
		if f.positions[1] != site {
			t.Errorf("positions[1] = %+v, want the spawn site %+v second", f.positions[1], site)
		}
	})
}

// TestTrimmedShippedLogosFrame covers a dotless main module named
// logos, whose trimmed paths overlap the shipped packages under
// logos/. The child finding must skip the shipped logos/slog frames
// at logos/slog/logger.lgo:122 and logos/slog/logger.lgo:77, which
// the user did not write, and identify main.worker at
// logos/cmd/app/main.lgo:22 instead. A neighboring application
// package, logos/slogapp, is still the user's frame.
func TestTrimmedShippedLogosFrame(t *testing.T) {
	info := &debug.BuildInfo{
		Path: "logos/cmd/app",
		Main: debug.Module{Path: "logos", Version: "(devel)"},
	}
	classifier := sourceClassifier{sources: sourcesOfBuildInfo(info)}
	sitePC := leakWitnessSitePC()
	site := at(sitePC, "the group started this child here")

	t.Run("shipped logos/slog frame is skipped to the application frame", func(t *testing.T) {
		dump := `goroutine 7 [chan receive, 2 minutes]:
logos/slog.(*Logger).log(...)
	logos/slog/logger.lgo:122 +0x45
logos/slog.(*Logger).Info(...)
	logos/slog/logger.lgo:77 +0x45
main.worker(...)
	logos/cmd/app/main.lgo:22 +0x45
`
		f := stalledChild{goroutine: 7, site: sitePC}.finding(dump, classifier.written)
		if f.rule != "conc::group_child_stalled" {
			t.Errorf("rule = %q, want conc::group_child_stalled", f.rule)
		}
		if len(f.positions) != 2 {
			t.Fatalf("positions = %+v, want logos/cmd/app/main.lgo:22 and the spawn site %+v", f.positions, site)
		}
		if f.positions[0].file != "logos/cmd/app/main.lgo" || f.positions[0].line != 22 {
			t.Errorf("positions[0] = %+v, want logos/cmd/app/main.lgo:22: logos/slog.(*Logger).log at logos/slog/logger.lgo:122 is a shipped package frame, so the finding must skip it to main.worker instead of reporting the shipped frame", f.positions[0])
		}
		if f.positions[1] != site {
			t.Errorf("positions[1] = %+v, want the spawn site %+v second", f.positions[1], site)
		}
	})

	t.Run("neighboring application package is still the user's frame", func(t *testing.T) {
		dump := `goroutine 7 [chan receive, 2 minutes]:
logos/slogapp.(*Worker).Run(...)
	logos/slogapp/worker.lgo:31 +0x45
main.worker(...)
	logos/cmd/app/main.lgo:22 +0x45
`
		f := stalledChild{goroutine: 7, site: sitePC}.finding(dump, classifier.written)
		if len(f.positions) != 2 {
			t.Fatalf("positions = %+v, want logos/slogapp/worker.lgo:31 and the spawn site %+v", f.positions, site)
		}
		if f.positions[0].file != "logos/slogapp/worker.lgo" || f.positions[0].line != 31 {
			t.Errorf("positions[0] = %+v, want logos/slogapp/worker.lgo:31: a neighboring application package of the logos module outside the shipped logos/slog package is still written by the user", f.positions[0])
		}
		if f.positions[1] != site {
			t.Errorf("positions[1] = %+v, want the spawn site %+v second", f.positions[1], site)
		}
	})
}

// TestTrimmedPlainGoLogosFrame covers a trimmed plain Go application
// in a dotless main module named logos with main package
// logos/cmd/app. The application contains its own Go package at
// logos/slog, so a frame in the plain Go file logos/slog/user.go is
// a frame the user wrote, unlike the shipped logos/slog frames in
// .lgo files skipped by TestTrimmedShippedLogosFrame. The innermost
// user frame of that goroutine must be logos/slog/user.go:47.
func TestTrimmedPlainGoLogosFrame(t *testing.T) {
	info := &debug.BuildInfo{
		Path: "logos/cmd/app",
		Main: debug.Module{Path: "logos", Version: "(devel)"},
	}
	classifier := sourceClassifier{sources: sourcesOfBuildInfo(info)}
	dump := `goroutine 7 [chan receive, 2 minutes]:
logos/slog.Log(...)
	logos/slog/user.go:47 +0x45
main.worker(...)
	logos/cmd/app/main.go:22 +0x45
`
	want := position{file: "logos/slog/user.go", line: 47}
	for stack := range stacksOf(dump) {
		if stack.id != 7 {
			continue
		}
		got, ok := stack.innermost(classifier.written)
		if !ok || got != want {
			t.Errorf("innermost = %+v, %t, want %+v, true: logos/slog.Log at logos/slog/user.go:47 is a plain Go file in the user's logos/slog package, so it must be selected instead of skipping to main.worker at logos/cmd/app/main.go:22 as the shipped .lgo frames are skipped", got, ok, want)
		}
		return
	}
	t.Fatal("the dump gave no goroutine 7")
}

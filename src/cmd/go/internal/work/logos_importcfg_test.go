// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"bytes"
	"fmt"
	"io"
	"slices"
	"testing"

	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
)

func ownerTestAction(path, file, archive string, deps ...*Action) *Action {
	pkg := new(load.Package)
	pkg.ImportPath = path
	pkg.GoFiles = []string{file}
	return &Action{Package: pkg, built: archive, Deps: deps}
}

func ownerTestPaths(actions []*Action) []string {
	paths := make([]string, len(actions))
	for i, a := range actions {
		paths[i] = a.Package.ImportPath
	}
	return paths
}

func TestLogosSynthImportsGoWrapperClosure(t *testing.T) {
	old := cfg.BuildN
	cfg.BuildN = false
	t.Cleanup(func() { cfg.BuildN = old })
	goLeaf := ownerTestAction("example/goleaf", "leaf.go", "leaf.a")
	privateOwner := ownerTestAction("example/private", "p.lgo", "p.a", goLeaf)
	owner := ownerTestAction("example/owner", "o.lgo", "o.a", privateOwner)
	direct := ownerTestAction("example/direct", "d.lgo", "d.a")
	unbuilt := ownerTestAction("example/unbuilt", "u.lgo", "")
	bridge := &Action{Deps: []*Action{owner, owner, direct, unbuilt}}
	wrapper := ownerTestAction("example/wrapper", "w.go", "w.a", bridge)
	root := ownerTestAction("example/main", "m.go", "m.a", wrapper, direct)
	bridge.Deps = append(bridge.Deps, root)
	got := ownerTestPaths(logosSynthImports(root))
	want := []string{"example/owner", "example/private"}
	if !slices.Equal(got, want) {
		t.Fatalf("transitive lgo owners = %v, want %v (deduplicated, sorted, direct/unbuilt/Go excluded)", got, want)
	}
}

func TestLogosSynthImportsLgoKeepsFullClosure(t *testing.T) {
	old := cfg.BuildN
	cfg.BuildN = false
	t.Cleanup(func() { cfg.BuildN = old })
	leaf := ownerTestAction("example/leaf", "leaf.go", "leaf.a")
	owner := ownerTestAction("example/owner", "owner.lgo", "owner.a", leaf)
	direct := ownerTestAction("example/direct", "direct.go", "direct.a", owner)
	root := ownerTestAction("example/main", "main.lgo", "main.a", direct)
	got := ownerTestPaths(logosSynthImports(root))
	want := []string{"example/leaf", "example/owner"}
	if !slices.Equal(got, want) {
		t.Fatalf("lgo synthesis closure = %v, want %v", got, want)
	}
}

func TestLogosSynthImportsOrdinaryGoAndDryRun(t *testing.T) {
	old := cfg.BuildN
	cfg.BuildN = false
	t.Cleanup(func() { cfg.BuildN = old })
	leaf := ownerTestAction("example/leaf", "leaf.go", "leaf.a")
	direct := ownerTestAction("example/direct", "direct.go", "direct.a", leaf)
	root := ownerTestAction("example/main", "main.go", "main.a", direct)
	if got := logosSynthImports(root); len(got) != 0 {
		t.Fatalf("ordinary Go compile changed: %v", ownerTestPaths(got))
	}
	if got := logosSynthImports(&Action{Deps: []*Action{root}}); len(got) != 0 {
		t.Fatal("non-package action acquired synthetic imports")
	}
	root.Package.GoFiles = []string{"main.lgo"}
	cfg.BuildN = true
	if got := logosSynthImports(root); len(got) != 0 {
		t.Fatal("dry run acquired unresolved archive paths")
	}
}

func TestLogosSynthImportsOrderAndDirectFallback(t *testing.T) {
	old := cfg.BuildN
	cfg.BuildN = false
	t.Cleanup(func() { cfg.BuildN = old })

	// Unsorted transitive .lgo packages must come out strictly sorted by import path.
	zeta := ownerTestAction("example/zeta", "z.lgo", "z.a")
	zeta.buildID = "act/z-id"
	alphaFirst := ownerTestAction("example/alpha", "a.lgo", "a-first.a")
	alphaFirst.buildID = "act/a-first"
	alphaSecond := ownerTestAction("example/alpha", "a.lgo", "a-second.a")
	alphaSecond.buildID = "act/a-second"
	mid := ownerTestAction("example/mid", "m.lgo", "m.a", alphaFirst, alphaSecond)
	mid.buildID = "act/m-id"

	// Unbuilt non-standard direct dep falls back to the first built archive in the closure.
	fallbackReal := ownerTestAction("example/fallback", "f.go", "f-real.a")
	fallbackReal.buildID = "act/f-id"
	fallbackDirect := ownerTestAction("example/fallback", "f.go", "", fallbackReal)

	// Unbuilt standard direct dep must not synthesize a transitive standard archive.
	stdReal := ownerTestAction("fmt", "fmt.go", "fmt.a")
	stdReal.Package.Standard = true
	stdDirect := ownerTestAction("fmt", "fmt.go", "DO NOT USE - pseudo", stdReal)
	stdDirect.Package.Standard = true

	wrapper := ownerTestAction("example/wrapper", "w.go", "w.a", zeta, mid)
	// Attach internal build sub-actions shaped like CompileAction output.
	wrapperCache := &Action{Mode: "build check cache", Package: wrapper.Package, Deps: wrapper.Deps}
	wrapperCover := &Action{Mode: "cover", Package: wrapper.Package, Deps: []*Action{wrapperCache}}
	wrapperCgo := &Action{Mode: "collect cgo", Deps: []*Action{{Mode: "cgo compile x.c", Deps: []*Action{{Mode: "cgo run", Package: wrapper.Package, Deps: []*Action{wrapperCache, wrapperCover}}}}}}
	wrapper.Deps = append(wrapper.Deps, wrapperCache, wrapperCover, wrapperCgo)

	root := ownerTestAction("example/main", "main.go", "main.a", wrapper, fallbackDirect, stdDirect)

	got := logosSynthImports(root)
	wantPaths := []string{"example/alpha", "example/fallback", "example/mid", "example/zeta"}
	if gotPaths := ownerTestPaths(got); !slices.Equal(gotPaths, wantPaths) {
		t.Fatalf("synth paths = %v, want %v", gotPaths, wantPaths)
	}
	if got[0] != alphaFirst {
		t.Fatalf("duplicate import path selected %q, want first DFS archive %q", got[0].built, alphaFirst.built)
	}

	var idBuf, cfgBuf bytes.Buffer
	writeLogosSynthActionID(&idBuf, got)
	writeLogosSynthImportCfg(&cfgBuf, got)
	wantID := "synthimport example/alpha a-first\n" +
		"synthimport example/fallback f-id\n" +
		"synthimport example/mid m-id\n" +
		"synthimport example/zeta z-id\n"
	if idBuf.String() != wantID {
		t.Fatalf("action ID lines =\n%s\nwant:\n%s", idBuf.String(), wantID)
	}
	wantCfg := "packagefile example/alpha=a-first.a\n" +
		"packagefile example/fallback=f-real.a\n" +
		"packagefile example/mid=m.a\n" +
		"packagefile example/zeta=z.a\n"
	if cfgBuf.String() != wantCfg {
		t.Fatalf("importcfg lines =\n%s\nwant:\n%s", cfgBuf.String(), wantCfg)
	}
}

func TestLogosSynthActionIDMissingBuildIDsAndLiveReads(t *testing.T) {
	old := cfg.BuildN
	cfg.BuildN = false
	t.Cleanup(func() { cfg.BuildN = old })

	emptyID := ownerTestAction("example/a-empty", "a.lgo", "a.a")
	trailingSep := ownerTestAction("example/b-sep", "b.lgo", "b.a")
	trailingSep.buildID = "action-only/"
	fullID := ownerTestAction("example/c-full", "c.lgo", "c.a")
	fullID.buildID = "act/content-c"
	noArchive := ownerTestAction("example/d-unbuilt", "d.lgo", "")
	noArchive.buildID = "act/content-d"
	pseudoCached := ownerTestAction("example/e-pseudo", "e.lgo", "DO NOT USE - main build pseudo-cache built")
	pseudoCached.buildID = "act/content-e"

	mid := ownerTestAction("example/mid", "mid.go", "mid.a", fullID, emptyID, trailingSep, noArchive, pseudoCached)
	root := ownerTestAction("example/main", "main.go", "main.a", mid)

	var idBefore, cfgBefore bytes.Buffer
	logosSynthActionID(&idBefore, root)
	logosSynthImportCfg(&cfgBefore, root)

	wantIDBefore := "synthimport example/a-empty \n" +
		"synthimport example/b-sep \n" +
		"synthimport example/c-full content-c\n"
	if idBefore.String() != wantIDBefore {
		t.Fatalf("missing buildIDs action ID =\n%s\nwant:\n%s", idBefore.String(), wantIDBefore)
	}
	wantCfgBefore := "packagefile example/a-empty=a.a\n" +
		"packagefile example/b-sep=b.a\n" +
		"packagefile example/c-full=c.a\n"
	if cfgBefore.String() != wantCfgBefore {
		t.Fatalf("missing buildIDs importcfg =\n%s\nwant:\n%s", cfgBefore.String(), wantCfgBefore)
	}

	// Mutating build state must be observed on subsequent calls (no stale cache on Action).
	emptyID.buildID = "act/content-a"
	noArchive.built = "d.a"

	var idAfter, cfgAfter bytes.Buffer
	logosSynthActionID(&idAfter, root)
	logosSynthImportCfg(&cfgAfter, root)

	wantIDAfter := "synthimport example/a-empty content-a\n" +
		"synthimport example/b-sep \n" +
		"synthimport example/c-full content-c\n" +
		"synthimport example/d-unbuilt content-d\n"
	if idAfter.String() != wantIDAfter {
		t.Fatalf("live re-read action ID =\n%s\nwant:\n%s", idAfter.String(), wantIDAfter)
	}
	wantCfgAfter := "packagefile example/a-empty=a.a\n" +
		"packagefile example/b-sep=b.a\n" +
		"packagefile example/c-full=c.a\n" +
		"packagefile example/d-unbuilt=d.a\n"
	if cfgAfter.String() != wantCfgAfter {
		t.Fatalf("live re-read importcfg =\n%s\nwant:\n%s", cfgAfter.String(), wantCfgAfter)
	}
}

// Bounded allocation guard for the repeated-dependency graph (n=64 PlainGo64).
// Parent measured a pair of logosSynthImports calls (the actionID + importcfg
// path) at 62 allocs pre-change vs 36 post-change; the bound stays below
// pre-change behavior with headroom for allocator variance.
func TestLogosSynthImportsRepeatedGraphBoundedAllocs(t *testing.T) {
	old := cfg.BuildN
	cfg.BuildN = false
	t.Cleanup(func() { cfg.BuildN = old })
	root := makeBenchSynthGraph(synthBenchCase{n: 64})
	if got := logosSynthImports(root); len(got) != 0 {
		t.Fatalf("plain repeated graph synthesized %v, want none", ownerTestPaths(got))
	}
	const runs = 100
	allocs := testing.AllocsPerRun(runs, func() {
		_ = logosSynthImports(root)
		_ = logosSynthImports(root)
	})
	if allocs > 50 {
		t.Fatalf("repeated-graph synth pair allocs = %v, want <= 50 (pre-change 62, post-change 36)", allocs)
	}
}

type synthBenchCase struct {
	name            string
	n               int
	rootLogos       bool
	transitiveLogos bool
}

func makeBenchSynthGraph(tc synthBenchCase) *Action {
	n := tc.n
	nodes := make([]*Action, n)
	for i := range n {
		file := fmt.Sprintf("p%03d.go", i)
		if tc.transitiveLogos && i%5 == 0 {
			file = fmt.Sprintf("p%03d.lgo", i)
		}
		var deps []*Action
		if i > 0 {
			deps = append(deps, nodes[i-1])
		}
		if i > 2 {
			deps = append(deps, nodes[i-3])
		}
		if i > 7 {
			deps = append(deps, nodes[i-7])
		}
		a := ownerTestAction(fmt.Sprintf("example/pkg%03d", i), file, fmt.Sprintf("pkg%03d.a", i), deps...)
		a.Mode = "build"
		a.buildID = fmt.Sprintf("act/id-%03d", i)
		cacheAct := &Action{Mode: "build check cache", Package: a.Package, Deps: deps}
		a.Deps = append(a.Deps, cacheAct)
		nodes[i] = a
	}
	rootFile := "main.go"
	if tc.rootLogos {
		rootFile = "main.lgo"
	}
	rootDeps := []*Action{nodes[n-1], nodes[n-2]}
	root := ownerTestAction("example/main", rootFile, "", rootDeps...)
	root.Mode = "build check cache"
	return root
}

func BenchmarkLogosSynthImports(b *testing.B) {
	oldBuildN := cfg.BuildN
	cfg.BuildN = false
	b.Cleanup(func() { cfg.BuildN = oldBuildN })

	cases := []synthBenchCase{
		{name: "PlainGo64", n: 64},
		{name: "GoWithLogos64", n: 64, transitiveLogos: true},
		{name: "LogosRoot64", n: 64, rootLogos: true, transitiveLogos: true},
	}
	for _, tc := range cases {
		root := makeBenchSynthGraph(tc)
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				synth := logosSynthImports(root)
				writeLogosSynthActionID(io.Discard, synth)
				writeLogosSynthImportCfg(io.Discard, synth)
			}
		})
		b.Run(tc.name+"/TwoWalk", func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				logosSynthActionID(io.Discard, root)
				logosSynthImportCfg(io.Discard, root)
			}
		})
	}
}

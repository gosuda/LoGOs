// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"fmt"
	"go/build"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
)

func benchmarkInputPackage(b *testing.B, count, size int) (*Builder, *load.Package) {
	b.Helper()
	dir := b.TempDir()
	builder := NewBuilder(dir, nil)
	b.Cleanup(func() {
		if err := builder.Close(); err != nil {
			b.Error(err)
		}
	})
	pkg := &load.Package{ImportPath: "example/inputs", Dir: dir}
	pkg.Internal.Build = new(build.Package)
	data := make([]byte, size)
	for i := range count {
		path := filepath.Join(dir, fmt.Sprintf("input%03d.lgo", i))
		if err := os.WriteFile(path, data, 0600); err != nil {
			b.Fatal(err)
		}
		pkg.GoFiles = append(pkg.GoFiles, path)
	}
	return builder, pkg
}

func BenchmarkVetRetention(b *testing.B) {
	for _, count := range []int{20, 64} {
		b.Run(fmt.Sprintf("Files%d", count), func(b *testing.B) {
			builder, pkg := benchmarkInputPackage(b, count, 128)
			var vets [100]*Action
			for i := range vets {
				dep := &Action{Mode: "build", Package: pkg, needVet: true, vetCfg: new(vetConfig)}
				vets[i] = &Action{Mode: "vet", Package: pkg, Deps: []*Action{dep}}
			}
			builder.buildActionID(vets[0].Deps[0])
			ctx := b.Context()
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			b.ReportAllocs()
			for b.Loop() {
				for _, vet := range vets {
					dep := vet.Deps[0]
					_, _, files, _, _, _ := builder.buildActionID(dep)
					dep.inputSnapshot = &inputSnapshot{files: files}
					if err := dep.inputSnapshot.captureFileInfo(); err != nil {
						b.Fatal(err)
					}
					if err := builder.vet(ctx, vet); err != nil {
						b.Fatal(err)
					}
				}
			}
			runtime.GC()
			runtime.ReadMemStats(&after)
			runtime.KeepAlive(&vets)
			b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc))/float64(len(vets)), "live-B/package")
		})
	}
}

func BenchmarkChangedInput(b *testing.B) {
	oldA, oldN := cfg.BuildA, cfg.BuildN
	cfg.BuildA, cfg.BuildN = true, false
	b.Cleanup(func() { cfg.BuildA, cfg.BuildN = oldA, oldN })
	const size = 32 << 10
	for _, count := range []int{8, 64, 400} {
		for _, parallel := range []int{1, 4} {
			b.Run(fmt.Sprintf("Files%d/Actions%d", count, parallel), func(b *testing.B) {
				builder, pkg := benchmarkInputPackage(b, count, size)
				actions := make([]*Action, parallel)
				for i := range actions {
					dep := &Action{Mode: "build", Package: pkg, needBuild: true, Objdir: builder.NewObjdir()}
					check := &Action{Mode: "build check cache", Package: pkg, Objdir: dep.Objdir}
					if _, err := builder.checkCacheForBuild(check, dep, ""); err != nil {
						b.Fatal(err)
					}
					if dep.inputSnapshot == nil || len(dep.inputSnapshot.files) != count {
						b.Fatal("incomplete input snapshot")
					}
					for _, file := range dep.inputSnapshot.files {
						if file.info == nil || file.info.Size() != size {
							b.Fatalf("missing input metadata for %s", file.path)
						}
					}
					actions[i] = dep
				}
				b.ReportAllocs()
				b.SetBytes(int64(parallel * count * size))
				for b.Loop() {
					var wg sync.WaitGroup
					for _, dep := range actions[1:] {
						wg.Go(func() {
							if path := changedInput(dep); path != "" {
								b.Errorf("unchanged input reported: %s", path)
							}
						})
					}
					path := changedInput(actions[0])
					wg.Wait()
					if path != "" {
						b.Fatalf("unchanged input reported: %s", path)
					}
				}
			})
		}
	}
}

func BenchmarkActionGraph(b *testing.B) {
	nodes := make([]*Action, 2000)
	b.ReportAllocs()
	for b.Loop() {
		for i := range nodes {
			nodes[i] = &Action{Mode: "build"}
		}
	}
	runtime.KeepAlive(nodes)
}

func BenchmarkPlainGoShared(b *testing.B) {
	shared := makeBenchSynthGraph(synthBenchCase{n: 64})
	graph := &Action{Deps: make([]*Action, 128)}
	for i := range graph.Deps {
		root := ownerTestAction(fmt.Sprintf("example/root%d", i), "root.go", "", shared.Deps...)
		root.Mode = "build check cache"
		graph.Deps[i] = root
	}
	resolve := func() {
		for _, root := range graph.Deps {
			if extra := logosSynthImports(root); len(extra) != 0 {
				b.Fatalf("unexpected imports: %v", ownerTestPaths(extra))
			}
		}
	}
	b.ReportAllocs()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for b.Loop() {
		actionList(graph)
		resolve()
	}
	runtime.ReadMemStats(&after)
	roots := float64(b.N) * float64(len(graph.Deps))
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/roots, "ns/root")
	b.ReportMetric(float64(after.Mallocs-before.Mallocs)/roots, "allocs/root")
	b.ReportMetric(testing.AllocsPerRun(10, resolve)/float64(len(graph.Deps)), "resolver-allocs/root")
}

func BenchmarkLogosSynthWriters(b *testing.B) {
	for _, tc := range []synthBenchCase{
		{name: "GoWithLogos64", n: 64, transitiveLogos: true},
		{name: "LogosRoot64", n: 64, transitiveLogos: true, rootLogos: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			synth := logosSynthImports(makeBenchSynthGraph(tc))
			want := 13
			if tc.rootLogos {
				want = 62
			}
			if len(synth) != want {
				b.Fatalf("got %d synthesized imports, want %d", len(synth), want)
			}
			b.ReportAllocs()
			for b.Loop() {
				writeLogosSynthActionID(io.Discard, synth)
				writeLogosSynthImportCfg(io.Discard, synth)
			}
		})
	}
}

func BenchmarkSharedMixed64(b *testing.B) {
	root := makeBenchSynthGraph(synthBenchCase{n: 64, transitiveLogos: true})
	actionList(root)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	b.ReportAllocs()
	for b.Loop() {
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 16 {
					if got := logosSynthImports(root); len(got) != 13 {
						b.Errorf("got %d synthesized imports, want 13", len(got))
						return
					}
				}
			})
		}
		wg.Wait()
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(root)
	b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)), "retained-B")
}

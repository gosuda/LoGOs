// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package work

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cmd/go/internal/cache"
	"cmd/go/internal/load"
)

func TestCgoDependencyNames(t *testing.T) {
	got, ok := cgoDependencyNames("cgo: src.c a\\ b.inc \\\n nested/noextension /usr/include/stdlib.h\n")
	want := []string{"src.c", "a b.inc", "nested/noextension", "/usr/include/stdlib.h"}
	if !ok || !slices.Equal(got, want) {
		t.Fatalf("got %q, %v; want %q", got, ok, want)
	}
	wrappedGot, wrappedOK := cgoDependencyNames("cgo: \\\n /long/path/to/cgo-gcc-input-123.c \\\n nested/type.inc\n")
	wrappedWant := []string{"/long/path/to/cgo-gcc-input-123.c", "nested/type.inc"}
	if !wrappedOK || !slices.Equal(wrappedGot, wrappedWant) {
		t.Fatalf("wrapped: got %q, %v; want %q", wrappedGot, wrappedOK, wrappedWant)
	}
	for _, rule := range []string{"", "cgo:", "a.o: a.c", "cgo: a.c\nother: dep", "cgo: a.c $(INPUT)", "cgo: a.c foo\\", "cgo: a.c foo#bar", "cgo: x\x00y"} {
		if deps, ok := cgoDependencyNames(rule); ok {
			t.Errorf("accepted ambiguous rule %q as %q", rule, deps)
		}
	}
}

func TestCgoIntermediateFlags(t *testing.T) {
	key := func(dir string, driver []string) cache.ActionID {
		h := cache.NewHash(t.Name())
		if !cgoFlags(h, dir, driver, []string{"-I", dir, "-ffile-prefix-map=" + filepath.Clean(dir) + "=/tmp/go-build", "-DNAME=$OBJDIR/"}) {
			t.Fatal("compiler flags unexpectedly rejected")
		}
		return h.Sum()
	}
	one, two := t.TempDir()+string(filepath.Separator), t.TempDir()+string(filepath.Separator)
	zig := []string{"zig", "cc", "-target", "x86_64-linux-gnu"}
	id := key(one, zig)
	if key(two, zig) != id {
		t.Fatal("temporary object directory affected key")
	}
	for _, argv := range [][]string{{"zig", "cc", "-target", "aarch64-linux-gnu"}, {"zig", "cc -target", "x86_64-linux-gnu"}, {"zig", "c++", "-target", "x86_64-linux-gnu"}} {
		if key(one, argv) == id {
			t.Errorf("driver %q aliases %q", argv, zig)
		}
	}
}

func TestCgoCompilerFlagRejectsTimeDependentMacro(t *testing.T) {
	h := cache.NewHash(t.Name())
	if cgoFlags(h, t.TempDir(), nil, []string{"-DSTAMP=__TIME__"}) {
		t.Fatal("time-dependent compiler definition accepted for object reuse")
	}
	h = cache.NewHash(t.Name() + "/benign")
	if !cgoFlags(h, t.TempDir(), nil, []string{"-DSTEP=1"}) {
		t.Fatal("constant compiler definition rejected")
	}
}

func TestCgoCacheInputValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "inc")
	if err := os.WriteFile(path, []byte("first"), 0666); err != nil {
		t.Fatal(err)
	}
	p := new(load.Package)
	p.Dir = dir
	a := &Action{Package: p, Objdir: t.TempDir() + string(filepath.Separator)}
	disk, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	c := &cgoCache{disk: disk, build: a, inputs: make(map[string][cache.HashSize]byte)}
	for _, paths := range [][]string{{"relative"}, {path, path}, {dir + string(filepath.Separator) + "." + string(filepath.Separator) + "inc"}, {dir}} {
		if _, ok := c.packageID(paths, nil); ok {
			t.Errorf("accepted invalid package inputs %q", paths)
		}
	}
	e := c.entry(a, cache.NewHash(t.Name()), map[string]bool{path: true})
	if e == nil || !e.unchanged() {
		t.Fatal("fresh dependency snapshot not usable")
	}
	if err := os.WriteFile(path, []byte("other"), 0666); err != nil {
		t.Fatal(err)
	}
	if e.unchanged() {
		t.Fatal("same-size header edit not detected")
	}
	if _, _, err := disk.Put(cache.Subkey(e.id, "inc"), strings.NewReader("bad")); err != nil {
		t.Fatal(err)
	}
	if e.restore(new(Builder), a, []string{path}) {
		t.Fatal("restored output outside objdir")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "other" {
		t.Fatalf("input overwritten: %q, %v", got, err)
	}
}

func TestCgoInputHashExternalUntracked(t *testing.T) {
	pkgDir := t.TempDir()
	extDir := t.TempDir()
	p := new(load.Package)
	p.Dir = pkgDir
	a := &Action{Package: p, Objdir: t.TempDir() + string(filepath.Separator)}
	disk, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	c := &cgoCache{disk: disk, build: a, inputs: make(map[string][cache.HashSize]byte)}
	cases := map[string]string{
		"incbin.h":           ".incbin \"blob.bin\"\n",
		"embed.h":            "#embed \"blob.bin\"\n",
		"date.h":             "static const char *date = __DATE__;\n",
		"has_include.h":      "#if __has_include(\"optional.h\")\n#endif\n",
		"has_include_next.h": "#if __has_include_next(\"optional.h\")\n#endif\n",
	}
	for name, content := range cases {
		path := filepath.Join(extDir, name)
		if err := os.WriteFile(path, []byte(content), 0666); err != nil {
			t.Fatal(err)
		}
		if _, ok := cgoInputHash(path); ok {
			t.Errorf("%s: cgoInputHash accepted untracked external header", name)
		}
		if e := c.entry(a, cache.NewHash(t.Name()+"/"+name), map[string]bool{path: true}); e != nil {
			t.Errorf("%s: entry accepted untracked external header", name)
		}
	}
	benign := filepath.Join(extDir, "benign.h")
	if err := os.WriteFile(benign, []byte("#define BENIGN 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if _, ok := cgoInputHash(benign); !ok {
		t.Errorf("benign external header %s rejected by cgoInputHash", benign)
	}
	if !cgoUnsafeInputText("__has_include_next(\"optional.h\")") {
		t.Errorf("cgoUnsafeInputText accepted __has_include_next")
	}
	sdkDir := filepath.Join(extDir, "SDKs")
	if err := os.MkdirAll(sdkDir, 0777); err != nil {
		t.Fatal(err)
	}
	sdkConfig := filepath.Join(sdkDir, "config.h")
	if err := os.WriteFile(sdkConfig, []byte("#if __has_include(\"optional.h\")\n#endif\n"), 0666); err != nil {
		t.Fatal(err)
	}
	if _, ok := cgoInputHash(sdkConfig); ok {
		t.Errorf("%s: cgoInputHash accepted untracked external header", sdkConfig)
	}
	if e := c.entry(a, cache.NewHash(t.Name()+"/sdkconfig"), map[string]bool{sdkConfig: true}); e != nil {
		t.Errorf("%s: entry accepted untracked external header", sdkConfig)
	}
}

func TestCgoPreambleProbeTracksInclude(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	nested := filepath.Join(dir, "nested")
	if err := os.MkdirAll(nested, 0777); err != nil {
		t.Fatal(err)
	}
	inc := filepath.Join(nested, "type.inc")
	if err := os.WriteFile(inc, []byte("#define CGO_PROBE_TYPE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "probe.go")
	src := "package p\n\n/*\n#include \"nested/type.inc\"\n*/\nimport \"C\"\n"
	if err := os.WriteFile(file, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	probe := &cgoProbe{dir: dir, paths: make(map[string]bool)}
	if !probe.preamble([]string{compiler}, nil, nil, file) {
		t.Fatalf("preamble probe failed for %s", file)
	}
	if !probe.paths[inc] {
		t.Fatalf("probe paths %v do not contain %s", probe.paths, inc)
	}
}

func TestCgoPreambleProbeQuotedSearchOrder(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	incDir := t.TempDir()
	pkgInc := filepath.Join(dir, "config.inc")
	if err := os.WriteFile(pkgInc, []byte("#define CGO_PROBE_VALUE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	incInc := filepath.Join(incDir, "config.inc")
	if err := os.WriteFile(incInc, []byte("#define CGO_PROBE_VALUE 2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "probe.go")
	src := "package p\n\n/*\n#include \"config.inc\"\n*/\nimport \"C\"\n"
	if err := os.WriteFile(file, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	compilers := [][]string{{compiler}}
	if zig, err := exec.LookPath("zig"); err == nil {
		compilers = append(compilers, []string{zig, "cc"})
	}
	for _, cc := range compilers {
		t.Run(strings.Join(cc, " "), func(t *testing.T) {
			probe := &cgoProbe{dir: dir, paths: make(map[string]bool)}
			if !probe.preamble(cc, nil, []string{"-I", incDir}, file) {
				t.Fatalf("preamble probe failed for %s", file)
			}
			if !probe.paths[incInc] {
				t.Fatalf("probe paths %v do not contain %s", probe.paths, incInc)
			}
			if probe.paths[pkgInc] {
				t.Fatalf("probe paths %v contain %s, want -I copy %s to win quoted search because cgo's -I . comes after CFLAGS -I", probe.paths, pkgInc, incInc)
			}
		})
	}
}

func TestCgoPreambleProbeAngleSearchOrder(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	incDir := t.TempDir()
	pkgInc := filepath.Join(dir, "config.inc")
	if err := os.WriteFile(pkgInc, []byte("#define CGO_PROBE_VALUE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	incInc := filepath.Join(incDir, "config.inc")
	if err := os.WriteFile(incInc, []byte("#define CGO_PROBE_VALUE 2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "probe.go")
	src := "package p\n\n/*\n#include <config.inc>\n*/\nimport \"C\"\n"
	if err := os.WriteFile(file, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	probe := &cgoProbe{dir: dir, paths: make(map[string]bool)}
	if !probe.preamble([]string{compiler}, nil, []string{"-I", incDir}, file) {
		t.Fatalf("preamble probe failed for %s", file)
	}
	if !probe.paths[incInc] {
		t.Fatalf("probe paths %v do not contain %s", probe.paths, incInc)
	}
	if probe.paths[pkgInc] {
		t.Fatalf("probe paths %v contain %s, want -I copy %s to win angle search", probe.paths, pkgInc, incInc)
	}
}

func TestCgoPreambleProbeTempSearchOrder(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	tmpRoot := t.TempDir()
	tmpDir := filepath.Join(tmpRoot, "tmp")
	if err := os.MkdirAll(tmpDir, 0777); err != nil {
		t.Fatal(err)
	}
	pkgRoot := t.TempDir()
	pkgDir := filepath.Join(pkgRoot, "pkg")
	if err := os.MkdirAll(pkgDir, 0777); err != nil {
		t.Fatal(err)
	}
	tmpInc := filepath.Join(tmpDir, "config.inc")
	if err := os.WriteFile(tmpInc, []byte("#define CGO_PROBE_VALUE 2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	tmpParentInc := filepath.Join(tmpRoot, "parent.inc")
	if err := os.WriteFile(tmpParentInc, []byte("#define CGO_PROBE_PARENT 2\n"), 0666); err != nil {
		t.Fatal(err)
	}
	pkgInc := filepath.Join(pkgDir, "config.inc")
	if err := os.WriteFile(pkgInc, []byte("#define CGO_PROBE_VALUE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	pkgParentInc := filepath.Join(pkgRoot, "parent.inc")
	if err := os.WriteFile(pkgParentInc, []byte("#define CGO_PROBE_PARENT 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(pkgDir, "probe.go")
	src := "package p\n\n/*\n#include \"config.inc\"\n#include \"../parent.inc\"\n*/\nimport \"C\"\n"
	if err := os.WriteFile(file, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	compilers := [][]string{{compiler}}
	if zig, err := exec.LookPath("zig"); err == nil {
		compilers = append(compilers, []string{zig, "cc"})
	}
	for _, cc := range compilers {
		t.Run(strings.Join(cc, " "), func(t *testing.T) {
			t.Setenv("TMPDIR", tmpDir)
			probe := &cgoProbe{dir: pkgDir, paths: make(map[string]bool)}
			if !probe.preamble(cc, nil, nil, file) {
				t.Fatalf("preamble probe failed for %s", file)
			}
			if !probe.paths[tmpInc] {
				t.Fatalf("probe paths %v do not contain %s, want TMPDIR copy to win matching cgo's temp-file lookup", probe.paths, tmpInc)
			}
			if !probe.paths[tmpParentInc] {
				t.Fatalf("probe paths %v do not contain %s, want TMPDIR parent copy to win matching cgo's temp-file lookup", probe.paths, tmpParentInc)
			}
			if probe.paths[pkgInc] {
				t.Fatalf("probe paths %v contain %s, want TMPDIR copy %s to win matching cgo's temp-file lookup", probe.paths, pkgInc, tmpInc)
			}
			if probe.paths[pkgParentInc] {
				t.Fatalf("probe paths %v contain %s, want TMPDIR parent copy %s to win matching cgo's temp-file lookup", probe.paths, pkgParentInc, tmpParentInc)
			}
		})
	}
}

func TestCgoInputHashCompilerHeaders(t *testing.T) {
	pkgDir := t.TempDir()
	includeDir := t.TempDir()
	userDir := t.TempDir()
	limits := filepath.Join(includeDir, "limits.h")
	if err := os.WriteFile(limits, []byte("#if __has_include_next(<limits.h>)\n#endif\n"), 0666); err != nil {
		t.Fatal(err)
	}
	feature := filepath.Join(userDir, "feature.h")
	if err := os.WriteFile(feature, []byte("#if __has_include_next(\"feature.inc\")\n#endif\n"), 0666); err != nil {
		t.Fatal(err)
	}
	p := new(load.Package)
	p.Dir = pkgDir
	a := &Action{Package: p, Objdir: t.TempDir() + string(filepath.Separator)}
	disk, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	c := &cgoCache{disk: disk, build: a, inputs: make(map[string][cache.HashSize]byte), compilerRoots: []string{includeDir}}
	if e := c.entry(a, cache.NewHash(t.Name()+"/compiler"), map[string]bool{limits: true}); e == nil {
		t.Error("entry rejected compiler header limits.h")
	}
	if e := c.entry(a, cache.NewHash(t.Name()+"/user"), map[string]bool{feature: true}); e != nil {
		t.Errorf("entry accepted user header %s with __has_include_next", feature)
	}
}

func TestCgoPreambleProbeContinuedDirective(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	inc := filepath.Join(dir, "type.inc")
	if err := os.WriteFile(inc, []byte("#define CGO_PROBE_TYPE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "probe.go")
	src := "package p\n\n/*\n#cgo CFLAGS: -DCGO_PROBE\n#if defined(CGO_PROBE_UNSET) \\\n\t|| !defined(CGO_PROBE_UNSET)\n#include \"type.inc\"\n#endif\n*/\nimport \"C\"\n"
	if err := os.WriteFile(file, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	probe := &cgoProbe{dir: dir, paths: make(map[string]bool)}
	if !probe.preamble([]string{compiler}, nil, nil, file) {
		t.Fatalf("preamble probe failed for %s", file)
	}
	if !probe.paths[inc] {
		t.Fatalf("probe paths %v do not contain %s", probe.paths, inc)
	}
}

func TestCgoPreambleProbeScriptFlags(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	nested := filepath.Join(dir, "nested")
	if err := os.MkdirAll(nested, 0777); err != nil {
		t.Fatal(err)
	}
	inc := filepath.Join(nested, "type.inc")
	if err := os.WriteFile(inc, []byte("#define CGO_PROBE_TYPE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "probe.go")
	src := "package p\n\n/*\n#include \"nested/type.inc\"\nstatic const int cgo_probe_type = CGO_PROBE_TYPE;\n*/\nimport \"C\"\n"
	if err := os.WriteFile(file, []byte(src), 0666); err != nil {
		t.Fatal(err)
	}
	objdir := t.TempDir()
	probe := &cgoProbe{dir: dir, paths: make(map[string]bool), env: []string{"TERM=dumb", "CGO_LDFLAGS=", "TOOLEXEC_IMPORTPATH=p"}}
	cc := append([]string{compiler}, "-DSTEP=1")
	var machine []string
	for _, arg := range new(Builder).gccArchArgs() {
		if strings.HasPrefix(arg, "-march=") || arg == "-mno-relax" {
			continue
		}
		machine = append(machine, arg)
	}
	options := []string{"-I", objdir, "-O2"}
	if !probe.preamble(cc, machine, options, file) {
		t.Fatalf("preamble probe failed for %s", file)
	}
	if !probe.paths[inc] {
		t.Fatalf("probe paths %v do not contain %s", probe.paths, inc)
	}
}

func TestCgoProbeIgnoresPrefixMap(t *testing.T) {
	compiler, err := exec.LookPath("cc")
	if err != nil {
		compiler, err = exec.LookPath("gcc")
	}
	if err != nil {
		t.Skip("no C compiler available")
	}
	dir := t.TempDir()
	inc := filepath.Join(dir, "probe.inc")
	if err := os.WriteFile(inc, []byte("#define CGO_PROBE_TYPE 1\n"), 0666); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "probe.c")
	if err := os.WriteFile(file, []byte("#include \"probe.inc\"\n"), 0666); err != nil {
		t.Fatal(err)
	}
	probe := &cgoProbe{dir: dir, paths: make(map[string]bool)}
	args := []string{compiler, "-ffile-prefix-map=" + dir + "=/tmp/go-build", "-fdebug-prefix-map=" + dir + "=/tmp/go-build"}
	if !probe.dependencies(args, "probe.c") {
		t.Fatalf("probe dependencies failed for probe.c: %v", probe.paths)
	}
	if !probe.paths[inc] {
		t.Fatalf("probe paths %v do not contain %s", probe.paths, inc)
	}
	for dep := range probe.paths {
		if strings.HasPrefix(dep, "/tmp/go-build/") {
			t.Fatalf("probe paths %v contain remapped path %s", probe.paths, dep)
		}
	}
}

func TestCgoIncrementalOptInGate(t *testing.T) {
	t.Setenv("LOGOS_CGO_INCREMENTAL", "")
	p := new(load.Package)
	p.Dir = t.TempDir()
	a := &Action{Package: p, Objdir: t.TempDir() + string(filepath.Separator)}
	base := cache.ActionID{1}
	if got, gotBase := new(Builder).newCgoCache(a, base); got != nil || gotBase != base {
		t.Fatalf("newCgoCache without opt-in = (%v, %v); want (nil, %v)", got, gotBase, base)
	}
}

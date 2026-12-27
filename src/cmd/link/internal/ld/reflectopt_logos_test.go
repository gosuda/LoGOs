// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogosReflectOptActivationAndClassifiers(t *testing.T) {
	origOpt := *flagLogosReflectOpt
	defer func() {
		*flagLogosReflectOpt = origOpt
	}()

	ctxt := &Link{BuildMode: BuildModeExe}
	*flagLogosReflectOpt = false
	if logosReflectOptEnabled(ctxt) {
		t.Fatal("expected plain go link default (-logos.reflectopt=false) to keep logosReflectOpt disabled")
	}

	*flagLogosReflectOpt = true
	if !logosReflectOptEnabled(ctxt) {
		t.Fatal("expected -logos.reflectopt to enable optimization for static exe")
	}

	for _, blocked := range []*Link{
		{BuildMode: BuildModePlugin},
		{BuildMode: BuildModeShared},
		{BuildMode: BuildModeExe, canUsePlugins: true},
		{BuildMode: BuildModeExe, linkShared: true},
	} {
		if logosReflectOptEnabled(blocked) {
			t.Fatalf("expected %+v to disable logosReflectOpt", blocked)
		}
	}

	if !logosIsAnyReflectSym("reflect.ValueOf") || !logosIsAnyReflectSym("internal/reflectlite.TypeOf") {
		t.Fatal("expected reflect and reflectlite symbols to be recognized")
	}
	if logosIsAnyReflectSym("runtime.convT") {
		t.Fatal("did not expect runtime.convT to count as reflect package symbol")
	}
	if !logosIsMethodSigInspectorSym("reflect.(*rtype).Method") ||
		!logosIsMethodSigInspectorSym("reflect.Value.Method") ||
		!logosIsMethodSigInspectorSym("reflect.StructOf") {
		t.Fatal("expected method signature inspector symbols to be recognized")
	}
	if logosIsMethodSigInspectorSym("reflect.TypeOf") {
		t.Fatal("did not expect reflect.TypeOf to trigger full method signature retention")
	}
}

func TestLogosReflectOptEndToEndPruningAndSize(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	logosBin := filepath.Join(testenv.GOROOT(t), "bin", "logos")
	if _, err := os.Stat(logosBin); err != nil {
		t.Skipf("logos driver not present at %s: %v", logosBin, err)
	}

	const indexedMethodProg = `package main

import "reflect"

type HeavyService struct {
	ID      int64  ` + "`json:\"id\" db:\"service_id\"`" + `
	Title   string ` + "`json:\"title\"`" + `
	Enabled bool
}

var sink [32]int

//go:noinline
func (h HeavyService) UnusedHeavyReportA() string {
	var buf [256]byte
	for i := range buf {
		buf[i] = byte((int(h.ID) + i*13) & 0x7f)
	}
	sink[0] = int(buf[17])
	return h.Title + ":" + string(buf[:32])
}

//go:noinline
func (h HeavyService) UnusedHeavyReportB() int64 {
	acc := h.ID
	for i := 1; i <= 64; i++ {
		acc = acc*31 + int64(i^len(h.Title))
	}
	sink[1] = int(acc)
	return acc
}

//go:noinline
func (h HeavyService) ChosenPing() int64 {
	return h.ID + 99
}

func main() {
	svc := HeavyService{ID: 7, Title: "alpha", Enabled: true}
	if reflect.TypeFor[HeavyService]().Name() != "HeavyService" {
		panic("bad Name")
	}
	if reflect.TypeFor[HeavyService]().String() != "main.HeavyService" {
		panic("bad String")
	}
	if !reflect.TypeOf(svc).Comparable() || reflect.TypeOf(svc).NumField() != 3 {
		panic("bad Comparable/NumField")
	}
	if reflect.TypeFor[HeavyService]().Field(0).Tag.Get("db") != "service_id" {
		panic("bad StructTag.Get")
	}
	if reflect.ValueOf(svc).Field(0).Int() != 7 || reflect.ValueOf(svc).FieldByName("Title").String() != "alpha" {
		panic("bad Value.Field/FieldByName")
	}
	if reflect.ValueOf(svc).IsZero() || !reflect.ValueOf(HeavyService{}).IsZero() {
		panic("bad IsZero")
	}
	if !reflect.DeepEqual(svc, HeavyService{ID: 7, Title: "alpha", Enabled: true}) {
		panic("bad DeepEqual")
	}
	res := reflect.ValueOf(svc).Method(0).Interface().(func() int64)()
	if res != 106 {
		panic("bad Method(0)")
	}
	println("ok", res)
}
`

	const pureFoldProg = `package main

import "reflect"

type Config struct {
	Port int64  ` + "`json:\"port\" env:\"APP_PORT\"`" + `
	Host string ` + "`json:\"host\"`" + `
}

func main() {
	cfg := Config{Port: 8080, Host: "localhost"}
	alloc := reflect.New(reflect.TypeFor[Config]()).Interface().(*Config)
	alloc.Port = reflect.ValueOf(cfg).Field(0).Int()
	alloc.Host = reflect.ValueOf(cfg).FieldByName("Host").String()
	if reflect.TypeOf(cfg).Name() != "Config" || !reflect.TypeOf(cfg).Comparable() {
		panic("bad type meta")
	}
	if reflect.TypeFor[Config]().Field(0).Tag.Get("env") != "APP_PORT" {
		panic("bad tag")
	}
	if reflect.ValueOf(*alloc).IsZero() || !reflect.DeepEqual(*alloc, cfg) {
		panic("bad value check")
	}
	println("folded", alloc.Host, alloc.Port)
}
`

	env := append(os.Environ(), "GOPROXY=off", "GOTOOLCHAIN=local", "GOROOT="+testenv.GOROOT(t))

	buildAndInspect := func(name, src, logosToml, wantOut string) (strippedSize int64, nmOut string) {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/reflectsize\n\ngo 1.27\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if logosToml != "" {
			if err := os.WriteFile(filepath.Join(dir, "logos.toml"), []byte(logosToml), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		fullExe := filepath.Join(dir, name+".full.exe")
		cmd := exec.Command(logosBin, "build", "-o", fullExe, ".")
		cmd.Dir = dir
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("logos build (%s) failed: %v\n%s", name, err, out)
		}
		nmCmd := exec.Command(logosBin, "tool", "nm", fullExe)
		nmCmd.Env = env
		nmBytes, err := nmCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("logos tool nm (%s) failed: %v\n%s", name, err, nmBytes)
		}

		stripExe := filepath.Join(dir, name+".strip.exe")
		scmd := exec.Command(logosBin, "build", "-ldflags=-s -w", "-o", stripExe, ".")
		scmd.Dir = dir
		scmd.Env = env
		if out, err := scmd.CombinedOutput(); err != nil {
			t.Fatalf("logos stripped build (%s) failed: %v\n%s", name, err, out)
		}
		run := exec.Command(stripExe)
		out, err := run.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != wantOut {
			t.Fatalf("run %s failed: err=%v out=%q", name, err, out)
		}
		st, err := os.Stat(stripExe)
		if err != nil {
			t.Fatal(err)
		}
		return st.Size(), string(nmBytes)
	}

	noOptSize, noOptNM := buildAndInspect("indexed_noopt", indexedMethodProg, "[build]\nreflect_opt = false\n", "ok 106")
	optSize, optNM := buildAndInspect("indexed_opt", indexedMethodProg, "", "ok 106")

	t.Logf("indexed reflect.Value.Method(0) stripped size: reflect_opt=false -> %d bytes, reflect_opt=true -> %d bytes (saved %d bytes / %.1f KiB)",
		noOptSize, optSize, noOptSize-optSize, float64(noOptSize-optSize)/1024.0)

	if optSize >= noOptSize {
		t.Fatalf("expected reflect_opt=true (%d bytes) < reflect_opt=false (%d bytes)", optSize, noOptSize)
	}
	if !strings.Contains(noOptNM, "main.HeavyService.UnusedHeavyReportA") {
		t.Fatal("expected reflect_opt=false baseline to retain UnusedHeavyReportA in text symbols")
	}
	if strings.Contains(optNM, "main.HeavyService.UnusedHeavyReportA") || strings.Contains(optNM, "main.HeavyService.UnusedHeavyReportB") {
		t.Fatal("expected reflect_opt=true to prune UnusedHeavyReportA and UnusedHeavyReportB text symbols")
	}
	if !strings.Contains(optNM, "main.HeavyService.ChosenPing") {
		t.Fatal("expected reflect_opt=true to retain ChosenPing text symbol")
	}

	foldNoOptSize, foldNoOptNM := buildAndInspect("fold_noopt", pureFoldProg, "[build]\nreflect_opt = false\n", "folded localhost 8080")
	foldOptSize, foldOptNM := buildAndInspect("fold_opt", pureFoldProg, "", "folded localhost 8080")

	t.Logf("pure static reflect folding stripped size: reflect_opt=false -> %d bytes, reflect_opt=true -> %d bytes (saved %d bytes / %.1f KiB)",
		foldNoOptSize, foldOptSize, foldNoOptSize-foldOptSize, float64(foldNoOptSize-foldOptSize)/1024.0)

	if foldOptSize >= foldNoOptSize {
		t.Fatalf("expected pure-folded reflect_opt=true (%d bytes) < reflect_opt=false (%d bytes)", foldOptSize, foldNoOptSize)
	}
	if !strings.Contains(foldNoOptNM, "reflect.DeepEqual") {
		t.Fatal("expected reflect_opt=false baseline to link reflect.DeepEqual")
	}
	if strings.Contains(foldOptNM, "reflect.DeepEqual") || strings.Contains(foldOptNM, "reflect.ValueOf") {
		t.Fatal("expected reflect_opt=true to eliminate reflect.DeepEqual and reflect.ValueOf when all reflect uses fold statically")
	}
}

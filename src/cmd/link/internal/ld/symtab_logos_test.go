// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"internal/platform"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"cmd/link/internal/sym"
)

func TestLogosShouldPruneSyntheticDataSym(t *testing.T) {
	type tc struct {
		name          string
		st            sym.SymKind
		contentHashed bool
		hasGoType     bool
		want          bool
	}
	cases := []tc{
		// Compiler- and linker-generated type/itab/func/string/map/closure records.
		{"type:*", sym.STYPE, false, false, true},
		{"type:main.Widget", sym.SRODATA, false, false, true},
		{"type:.namedata.*main.Widget", sym.SRODATA, true, false, true},
		{"type:.importpath.example.com/pkg.", sym.SRODATA, false, false, true},
		{"type:.gcmask.main.Widget", sym.SNOPTRBSS, false, false, true},
		{"go:itab.main.Widget,main.Runner", sym.SRODATA, false, false, true},
		{"go:func.*", sym.SPCLNTAB, false, false, true},
		{"go:funcdesc", sym.SGOFUNC, false, false, true},
		{"go:func.example", sym.SRODATA, false, false, true},
		{"go:string.*", sym.SGOSTRING, false, false, true},
		{"go:string.abc", sym.SRODATA, true, false, true},
		{"go:map.zero", sym.SRODATA, false, false, true},
		{"go:main.inittasks", sym.SNOPTRDATA, false, false, true},
		{"go:runtime.inittasks", sym.SNOPTRDATA, false, false, true},
		{"main.fn·f", sym.SGOFUNC, false, false, true},

		// Text functions (including generated equality/hash functions) are NEVER pruned.
		{"type:.eq.main.Widget", sym.STEXT, false, false, false},
		{"type:.eq.SS", sym.STEXT, false, false, false},
		{"type:.hash.main.Widget", sym.STEXT, false, false, false},
		{"main.TargetFunc", sym.STEXT, false, false, false},

		// Double-dot compiler-synthetic descriptors (with or without Aux GoType).
		{"main..stmp_0", sym.SRODATA, false, false, true},
		{"main..stmp_typed", sym.SDATA, false, true, true},
		{"runtime..stmp_42", sym.SDATA, false, true, true},
		{"example.com/pkg..stmp_42", sym.SNOPTRDATA, false, false, true},
		{"example.com/pkg..inittask", sym.SNOPTRDATA, false, false, true},
		{"example.com/pkg.generic..dict.int", sym.SRODATA, false, true, true},
		{"main..typeAssert.0", sym.SDATA, false, true, true},
		{"fmt..interfaceSwitch.1", sym.SDATA, false, true, true},
		{"runtime..interfaceSwitch.0", sym.SDATA, false, true, true},
		{"runtime..gobytes.2", sym.SNOPTRDATA, false, false, true},

		// Content-addressable Hashed64 / Hashed literal pools and GC bitmaps.
		{"$f64.3ff0000000000000", sym.SRODATA, true, false, true},
		{"$f32.3f800000", sym.SRODATA, true, false, true},
		{"$i32.0000002a", sym.SRODATA, true, false, true},
		{"$i64.000000000000002a", sym.SRODATA, true, false, true},
		{"$i128.0000000000000000000000000000002a", sym.SRODATA, true, false, true},
		{"gclocals·1234abcd", sym.SRODATA, true, false, true},
		{"gcargs·5678ef01", sym.SRODATA, true, false, true},

		// User globals whose names share suffixes or package segments with compiler
		// metadata must NEVER be pruned by name without goobj.Aux provenance.
		{"main.arginfo0", sym.SNOPTRDATA, false, false, false},
		{"main.arginfo0", sym.SRODATA, false, false, false},
		{"main.arginfo1", sym.SRODATA, false, false, false},
		{"main.argliveinfo", sym.SRODATA, false, false, false},
		{"main.wrapnil", sym.SNOPTRDATA, false, false, false},
		{"main.stkobj", sym.SDATA, false, false, false},
		{"main.opendefer", sym.SBSS, false, false, false},
		{"example.com/dict.DefaultTable", sym.SRODATA, false, false, false},
		{"example.com/map/init.Value", sym.SRODATA, false, false, false},
		{"gclocals.UserTable", sym.SRODATA, false, false, false},
		{"gcargs.UserTable", sym.SRODATA, false, false, false},
		{"$f64.not_content_hashed", sym.SRODATA, false, false, false},
		{"$f64.3ff0000000000000", sym.SRODATA, true, true, false},
		{"$f64.3ff0000000000000", sym.SDATA, true, false, false},

		// Runtime, buildinfo, FIPS-140, link, and plugin markers are always preserved.
		{"main.GlobalCounter", sym.SNOPTRDATA, false, true, false},
		{"runtime.buildVersion", sym.SRODATA, false, false, false},
		{"runtime.modinfo", sym.SRODATA, false, false, false},
		{"runtime.pclntab", sym.SRODATA, false, false, false},
		{"runtime.data", sym.SDATA, false, false, false},
		{"runtime..inittask", sym.SNOPTRDATA, false, false, false},
		{"go:buildid", sym.SRODATA, false, false, false},
		{"go:buildinfo", sym.SDATA, false, false, false},
		{"go:buildinfo.ref", sym.SRODATA, false, false, false},
		{"go:fipsinfo", sym.SDATA, false, false, false},
		{"go:textfipsstart", sym.SRODATA, false, false, false},
		{"go:textfipsend", sym.SRODATA, false, false, false},
		{"go:rodatafipsstart", sym.SRODATA, false, false, false},
		{"go:rodatafipsend", sym.SRODATA, false, false, false},
		{"go:noptrdatafipsstart", sym.SNOPTRDATA, false, false, false},
		{"go:noptrdatafipsend", sym.SNOPTRDATA, false, false, false},
		{"go:datafipsstart", sym.SDATA, false, false, false},
		{"go:datafipsend", sym.SDATA, false, false, false},
		{"go:link.abihashbytes", sym.SRODATA, false, false, false},
		{"go:plugin.tabs", sym.SRODATA, false, false, false},
	}
	for _, c := range cases {
		if got := logosShouldPruneSyntheticDataSym(c.name, c.st, c.contentHashed, c.hasGoType); got != c.want {
			t.Errorf("logosShouldPruneSyntheticDataSym(%q, %v, hashed=%v, typed=%v) = %v, want %v",
				c.name, c.st, c.contentHashed, c.hasGoType, got, c.want)
		}
	}
}

func TestLogosSymstripEndToEndInternalAndExternal(t *testing.T) {
	testenv.MustHaveGoBuild(t)
	if runtime.GOOS == "aix" || runtime.GOOS == "js" || runtime.GOOS == "wasip1" {
		t.Skipf("-logos.symstrip is inactive on %s", runtime.GOOS)
	}

	goTool := testenv.GoToolPath(t)
	dir := t.TempDir()
	writeFile := func(rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runCmd := func(workDir string, envExtra []string, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Dir = workDir
		if len(envExtra) > 0 {
			cmd.Env = append(os.Environ(), envExtra...)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v failed: %v\n%s", name, args, err, out)
		}
		return string(out)
	}

	t.Run("internal", func(t *testing.T) {
		appDir := filepath.Join(dir, "internalapp")
		writeFile("internalapp/go.mod", "module example.com/internalstrip\n\ngo 1.27\n")
		writeFile("internalapp/main.go", `package main

import (
	"fmt"
	"reflect"
)

type Greeter interface {
	Greet() string
	Scale(float64) float64
}

type KeyPair struct {
	Tag string
	Seq [2]string
}

type Metric[T ~int | ~float64] struct {
	Name string
	Val  T
}

func (m Metric[T]) Greet() string          { return "m:" + m.Name }
func (m Metric[T]) Scale(x float64) float64 { return x * float64(m.Val) * 3.141592653589793 }

var (
	arginfo0  = 10
	wrapnil   = 20
	stkobj    = 11
	opendefer = 1
)

//go:noinline
func TargetFunc[T ~int | ~float64](xs []T) T {
	var acc T
	for _, x := range xs {
		acc += x
	}
	return acc
}

//go:noinline
func Dispatch(code int, v any) string {
	switch code {
	case 0:
		return "c0"
	case 1:
		return "c1"
	case 2:
		return "c2"
	case 3:
		return "c3"
	case 4:
		return "c4"
	case 5:
		return "c5"
	}
	switch x := v.(type) {
	case Greeter:
		return x.Greet()
	case fmt.Stringer:
		return x.String()
	default:
		return "other"
	}
}

func main() {
	m := map[KeyPair]int{{Tag: "k", Seq: [2]string{"a", "b"}}: arginfo0 + wrapnil + stkobj + opendefer}
	var g Greeter = Metric[float64]{Name: "ok", Val: 1.41421356237}
	if _, ok := g.(Metric[float64]); !ok {
		panic("bad assert")
	}
	f := TargetFunc([]float64{1.25, 2.75})
	i := TargetFunc([]int{1, m[KeyPair{Tag: "k", Seq: [2]string{"a", "b"}}]})
	fmt.Printf("%s|%.2f|%d|%s\n", Dispatch(99, g), g.Scale(f), i, reflect.TypeOf(g).Name())
}
`)

		binBase := filepath.Join(appDir, "app_base.exe")
		binStrip := filepath.Join(appDir, "app_strip.exe")
		runCmd(appDir, []string{"CGO_ENABLED=0"}, goTool, "build", "-ldflags=-w -logos.symstrip=false", "-o", binBase, ".")
		runCmd(appDir, []string{"CGO_ENABLED=0"}, goTool, "build", "-ldflags=-w -logos.symstrip", "-o", binStrip, ".")

		if got := strings.TrimSpace(runCmd(appDir, nil, binStrip)); got != "m:ok|17.77|43|Metric[float64]" {
			t.Fatalf("unexpected stripped binary output %q", got)
		}
		if ver := runCmd(appDir, nil, goTool, "version", "-m", binStrip); !strings.Contains(ver, "example.com/internalstrip") {
			t.Fatalf("go version -m missing module metadata:\n%s", ver)
		}

		nmBase := runCmd(appDir, nil, goTool, "tool", "nm", binBase)
		nmStrip := runCmd(appDir, nil, goTool, "tool", "nm", binStrip)
		if len(strings.Split(strings.TrimSpace(nmStrip), "\n")) >= len(strings.Split(strings.TrimSpace(nmBase), "\n")) {
			t.Fatalf("expected stripped internal binary to have fewer symbols than baseline")
		}

		for _, wantRe := range []string{
			`(?m)\smain\.main$`,
			`(?m)\smain\.Dispatch$`,
			`(?m)\s[tT]\stype:\.eq\.`,
			`(?m)\smain\.arginfo0$`,
			`(?m)\smain\.wrapnil$`,
			`(?m)\smain\.stkobj$`,
			`(?m)\smain\.opendefer$`,
		} {
			if !regexp.MustCompile(wantRe).MatchString(nmStrip) {
				t.Errorf("expected preserved symbol matching %s in internal nm output", wantRe)
			}
		}
		for _, forbid := range []string{
			"type:*",
			"go:itab.",
			"go:func.*",
			"go:funcdesc",
			"go:string.*",
			"$f64.",
			"$f32.",
			"..stmp_",
			"..dict",
			"..typeAssert.",
			"..interfaceSwitch.",
			"main.Dispatch.arginfo",
		} {
			if strings.Contains(nmStrip, forbid) {
				t.Errorf("expected synthetic symbol pattern %q to be pruned from internal nm output", forbid)
			}
		}
	})

	t.Run("cgo_external", func(t *testing.T) {
		testenv.MustHaveCGO(t)
		cgoDir := filepath.Join(dir, "cgoapp")
		writeFile("cgoapp/go.mod", "module example.com/cgostrip\n\ngo 1.27\n")
		writeFile("cgoapp/main.go", `package main

/*
extern int GoCallback(int x);
static int invoke_cb(int x) {
	return GoCallback(x + 5);
}
*/
import "C"

import (
	"fmt"
	"reflect"
)

type Worker interface {
	Compute(float64) float64
}

type Scaler[T ~float64] struct {
	K T
}

func (s Scaler[T]) Compute(v float64) float64 {
	return float64(s.K)*v + 2.718281828459045
}

var (
	arginfo0  = 7
	wrapnil   = 8
	stkobj    = 9
	opendefer = 10
)

//export GoCallback
func GoCallback(x C.int) C.int {
	return x*2 + C.int(arginfo0+wrapnil+stkobj+opendefer)
}

//go:noinline
func JumpAndSwitch(k int, anyVal any) float64 {
	base := 0.0
	switch k {
	case 0:
		base = 1.1
	case 1:
		base = 2.2
	case 2:
		base = 3.3
	case 3:
		base = 4.4
	case 4:
		base = 5.5
	case 5:
		base = 6.6
	}
	switch w := anyVal.(type) {
	case Worker:
		return w.Compute(base)
	case float64:
		return w + base
	default:
		return base
	}
}

func main() {
	var w Worker = Scaler[float64]{K: 1.61803398875}
	if _, ok := w.(Scaler[float64]); !ok {
		panic("bad assert")
	}
	got := int(C.invoke_cb(10))
	val := JumpAndSwitch(3, w)
	fmt.Printf("cgo=%d|val=%.4f|type=%s\n", got, val, reflect.TypeOf(w).Name())
}
`)

		modes := []struct {
			name string
			args []string
		}{
			{"exe", nil},
		}
		if platform.BuildModeSupported(runtime.Compiler, "pie", runtime.GOOS, runtime.GOARCH) {
			modes = append(modes, struct {
				name string
				args []string
			}{"pie", []string{"-buildmode=pie"}})
		}

		for _, m := range modes {
			t.Run(m.name, func(t *testing.T) {
				binBase := filepath.Join(cgoDir, "cgo_base_"+m.name+".exe")
				binStrip := filepath.Join(cgoDir, "cgo_strip_"+m.name+".exe")
				baseArgs := append([]string{"build"}, m.args...)
				baseArgs = append(baseArgs, "-ldflags=-w -logos.symstrip=false", "-o", binBase, ".")
				stripArgs := append([]string{"build"}, m.args...)
				stripArgs = append(stripArgs, "-ldflags=-w -logos.symstrip", "-o", binStrip, ".")

				runCmd(cgoDir, []string{"CGO_ENABLED=1"}, goTool, baseArgs...)
				runCmd(cgoDir, []string{"CGO_ENABLED=1"}, goTool, stripArgs...)

				if got := strings.TrimSpace(runCmd(cgoDir, nil, binStrip)); got != "cgo=64|val=9.8376|type=Scaler[float64]" {
					t.Fatalf("unexpected cgo %s output %q", m.name, got)
				}
				if ver := runCmd(cgoDir, nil, goTool, "version", "-m", binStrip); !strings.Contains(ver, "example.com/cgostrip") {
					t.Fatalf("go version -m missing module metadata on cgo %s:\n%s", m.name, ver)
				}

				nmBase := runCmd(cgoDir, nil, goTool, "tool", "nm", binBase)
				nmStrip := runCmd(cgoDir, nil, goTool, "tool", "nm", binStrip)
				baseLines := len(strings.Split(strings.TrimSpace(nmBase), "\n"))
				stripLines := len(strings.Split(strings.TrimSpace(nmStrip), "\n"))
				if stripLines >= baseLines {
					t.Fatalf("expected cgo %s stripped symbol count (%d) < baseline (%d)", m.name, stripLines, baseLines)
				}

				for _, wantRe := range []string{
					`(?m)\s_?GoCallback$`,
					`(?m)\smain\.JumpAndSwitch$`,
					`(?m)\smain\.arginfo0$`,
					`(?m)\smain\.wrapnil$`,
					`(?m)\smain\.stkobj$`,
					`(?m)\smain\.opendefer$`,
				} {
					if !regexp.MustCompile(wantRe).MatchString(nmStrip) {
						t.Errorf("expected preserved symbol matching %s in cgo %s nm output", wantRe, m.name)
					}
				}
				for _, forbid := range []string{
					"$f64.",
					"$f32.",
					"go:func.*",
					"..typeAssert.",
					"..interfaceSwitch.",
					"main..stmp_",
					"main.JumpAndSwitch.arginfo",
					"main.JumpAndSwitch.jump",
				} {
					if strings.Contains(nmStrip, forbid) {
						t.Errorf("expected synthetic symbol pattern %q to be pruned from cgo %s nm output", forbid, m.name)
					}
				}
			})
		}
	})
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

const sliceBenchGoPkgSrc = `package slicebench

type Point struct {
	X float64
	Y float64
}

func EchoInt64(v []int64) []int64       { return v }
func EchoFloat64(v []float64) []float64 { return v }
func EchoInt(v []int) []int             { return v }
func EchoBool(v []bool) []bool          { return v }
func EchoPoints(v []Point) []Point      { return v }
`

func loadBenchPkgAndNativeSchema(b *testing.B) (*types.Package, types.Importer, *nativeSchema) {
	b.Helper()
	testenv.MustHaveGoBuild(b)
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "slicebench.go", sliceBenchGoPkgSrc, 0)
	if err != nil {
		b.Fatal(err)
	}
	imports := importer.Default()
	conf := types.Config{Importer: imports}
	pkg, err := conf.Check("example.com/slicebench", fset, []*ast.File{f}, nil)
	if err != nil {
		b.Fatal(err)
	}
	s, err := extractNativeSchema(pkg, imports, nil, "")
	if err != nil {
		b.Fatal(err)
	}
	return pkg, imports, s
}

func stripCGoFromMobileBridge(b *testing.B, raw []byte, exportMarker string) string {
	b.Helper()
	text := string(raw)
	_, tail, ok := strings.Cut(text, "import \"C\"\n")
	if !ok {
		b.Fatalf("generated bridge missing import C:\n%s", text)
	}
	expIdx := strings.Index(tail, exportMarker)
	if expIdx < 0 {
		b.Fatalf("generated bridge missing %q:\n%s", exportMarker, text)
	}
	return "package benchmain\n" + tail[:expIdx] + "\nvar _ = unsafe.Pointer(nil)\n"
}

func stripCGoFromNativeBridge(b *testing.B, raw []byte) string {
	b.Helper()
	text := string(raw)
	_, tail, ok := strings.Cut(text, "import \"C\"\n")
	if !ok {
		b.Fatalf("native bridge missing import C")
	}
	cHelperIdx := strings.Index(tail, "func logosWriteBuffer(")
	codecsIdx := strings.Index(tail, "\nfunc logosEnc") + 1
	dispatchIdx := strings.Index(tail, "func logosNativeDispatch(")
	if cHelperIdx < 0 || codecsIdx <= 0 || dispatchIdx < 0 {
		b.Fatalf("native bridge layout unexpected")
	}
	codecsPart := tail[codecsIdx:dispatchIdx]
	if fastIdx := strings.Index(codecsPart, "\n//export "); fastIdx >= 0 {
		codecsPart = codecsPart[:fastIdx]
	}
	return "package benchmain\n" + tail[:cHelperIdx] + "\n" + codecsPart
}

func findCodecIDByGoType(b *testing.B, src, encPrefix, writerType, goType string) string {
	b.Helper()
	re := regexp.MustCompile(`func ` + regexp.QuoteMeta(encPrefix) + `(\d+)\(w \*` + regexp.QuoteMeta(writerType) + `, v ` + regexp.QuoteMeta(goType) + `\)`)
	m := re.FindStringSubmatch(src)
	if m == nil {
		b.Fatalf("encoder for %s not found in:\n%s", goType, src)
	}
	return m[1]
}

func BenchmarkGoBridgeSliceCodecs(b *testing.B) {
	pkg, imports, ns := loadBenchPkgAndNativeSchema(b)
	root := b.TempDir()
	pkgDir := filepath.Join(root, "slicebench")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "go.mod"), []byte("module example.com/slicebench\n\ngo 1.27\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "slicebench.go"), []byte(sliceBenchGoPkgSrc), 0o644); err != nil {
		b.Fatal(err)
	}

	loaded := &loadedPackage{
		importPath: "example.com/slicebench",
		pkg:        pkg,
		importer:   imports,
	}
	schema, err := buildSchema(loaded)
	if err != nil {
		b.Fatalf("buildSchema: %v", err)
	}
	bridgeBytes, err := generateGoBridge(schema, "LogosBench", mobileProfileNone)
	if err != nil {
		b.Fatalf("generateGoBridge: %v", err)
	}
	pureBridge := stripCGoFromMobileBridge(b, bridgeBytes, "//export LogosBench_Call")

	idI64 := findCodecIDByGoType(b, pureBridge, "_logosEnc", "_logosWriter", "[]int64")
	idF64 := findCodecIDByGoType(b, pureBridge, "_logosEnc", "_logosWriter", "[]float64")
	idInt := findCodecIDByGoType(b, pureBridge, "_logosEnc", "_logosWriter", "[]int")
	idBool := findCodecIDByGoType(b, pureBridge, "_logosEnc", "_logosWriter", "[]bool")
	idPts := findCodecIDByGoType(b, pureBridge, "_logosEnc", "_logosWriter", "[]target.Point")

	nativeBytes, err := generateNativeBridge(ns)
	if err != nil {
		b.Fatalf("generateNativeBridge: %v", err)
	}
	pureNative := stripCGoFromNativeBridge(b, nativeBytes)
	nI64 := findCodecIDByGoType(b, pureNative, "logosEnc", "logosWireWriter", "[]int64")
	nF64 := findCodecIDByGoType(b, pureNative, "logosEnc", "logosWireWriter", "[]float64")
	nInt := findCodecIDByGoType(b, pureNative, "logosEnc", "logosWireWriter", "[]int")
	nBool := findCodecIDByGoType(b, pureNative, "logosEnc", "logosWireWriter", "[]bool")

	mobDir := filepath.Join(root, "mobbench")
	natDir := filepath.Join(root, "natbench")
	for _, d := range []string{mobDir, natDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			b.Fatal(err)
		}
	}
	workContent := "go 1.27\n\nuse (\n\t./slicebench\n\t./mobbench\n\t./natbench\n)\n"
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte(workContent), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mobDir, "go.mod"), []byte("module example.com/mobbench\n\ngo 1.27\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mobDir, "bridge.go"), []byte(pureBridge), 0o644); err != nil {
		b.Fatal(err)
	}
	mobTestSrc := fmt.Sprintf(`package benchmain

import (
	"testing"
	target "example.com/slicebench"
)

func BenchmarkMobileInt64_1024(b *testing.B) {
	in := make([]int64, 1024)
	for i := range in { in[i] = int64(i)*7 - 500 }
	w := &_logosWriter{b: make([]byte, 0, 8208)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		_logosEnc%[1]s(w, in)
		r := _logosReader{b: w.b}
		out := _logosDec%[1]s(&r)
		if len(out) != 1024 { b.Fatal(len(out)) }
	}
}

func BenchmarkMobileFloat64_1024(b *testing.B) {
	in := make([]float64, 1024)
	for i := range in { in[i] = float64(i) * 0.25 }
	w := &_logosWriter{b: make([]byte, 0, 8208)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		_logosEnc%[2]s(w, in)
		r := _logosReader{b: w.b}
		out := _logosDec%[2]s(&r)
		if len(out) != 1024 { b.Fatal(len(out)) }
	}
}

func BenchmarkMobileInt_1024(b *testing.B) {
	in := make([]int, 1024)
	for i := range in { in[i] = i*3 - 100 }
	w := &_logosWriter{b: make([]byte, 0, 8208)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		_logosEnc%[3]s(w, in)
		r := _logosReader{b: w.b}
		out := _logosDec%[3]s(&r)
		if len(out) != 1024 { b.Fatal(len(out)) }
	}
}

func BenchmarkMobileBool_1024(b *testing.B) {
	in := make([]bool, 1024)
	for i := range in { in[i] = i%%2 == 0 }
	w := &_logosWriter{b: make([]byte, 0, 1040)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		_logosEnc%[4]s(w, in)
		r := _logosReader{b: w.b}
		out := _logosDec%[4]s(&r)
		if len(out) != 1024 { b.Fatal(len(out)) }
	}
}

func BenchmarkMobilePoints_256(b *testing.B) {
	in := make([]target.Point, 256)
	for i := range in { in[i] = target.Point{X: float64(i), Y: float64(-i)} }
	w := &_logosWriter{b: make([]byte, 0, 4128)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		_logosEnc%[5]s(w, in)
		r := _logosReader{b: w.b}
		out := _logosDec%[5]s(&r)
		if len(out) != 256 { b.Fatal(len(out)) }
	}
}
`, idI64, idF64, idInt, idBool, idPts)
	if err := os.WriteFile(filepath.Join(mobDir, "bridge_test.go"), []byte(mobTestSrc), 0o644); err != nil {
		b.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(natDir, "go.mod"), []byte("module example.com/natbench\n\ngo 1.27\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(natDir, "native.go"), []byte(pureNative), 0o644); err != nil {
		b.Fatal(err)
	}
	natTestSrc := fmt.Sprintf(`package benchmain

import "testing"

func BenchmarkNativeInt_1024(b *testing.B) {
	in := make([]int, 1024)
	for i := range in { in[i] = i*3 - 100 }
	w := &logosWireWriter{b: make([]byte, 0, 8208)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		if st, msg := logosEnc%[3]s(w, in); st != 0 { b.Fatal(msg) }
		r := logosWireReader{b: w.b}
		out, st, msg := logosDec%[3]s(&r)
		if st != 0 || len(out) != 1024 { b.Fatal(st, msg) }
	}
}

func BenchmarkNativeBool_1024(b *testing.B) {
	in := make([]bool, 1024)
	for i := range in { in[i] = i%%2 == 0 }
	w := &logosWireWriter{b: make([]byte, 0, 1040)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		if st, msg := logosEnc%[4]s(w, in); st != 0 { b.Fatal(msg) }
		r := logosWireReader{b: w.b}
		out, st, msg := logosDec%[4]s(&r)
		if st != 0 || len(out) != 1024 { b.Fatal(st, msg) }
	}
}

func BenchmarkNativeInt64_1024(b *testing.B) {
	in := make([]int64, 1024)
	for i := range in { in[i] = int64(i)*7 - 500 }
	w := &logosWireWriter{b: make([]byte, 0, 8208)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		if st, msg := logosEnc%[1]s(w, in); st != 0 { b.Fatal(msg) }
		r := logosWireReader{b: w.b}
		out, st, msg := logosDec%[1]s(&r)
		if st != 0 || len(out) != 1024 { b.Fatal(st, msg) }
	}
}

func BenchmarkNativeFloat64_1024(b *testing.B) {
	in := make([]float64, 1024)
	for i := range in { in[i] = float64(i) * 0.25 }
	w := &logosWireWriter{b: make([]byte, 0, 8208)}
	b.ReportAllocs()
	for b.Loop() {
		w.b = w.b[:0]
		if st, msg := logosEnc%[2]s(w, in); st != 0 { b.Fatal(msg) }
		r := logosWireReader{b: w.b}
		out, st, msg := logosDec%[2]s(&r)
		if st != 0 || len(out) != 1024 { b.Fatal(st, msg) }
	}
}
`, nI64, nF64, nInt, nBool)
	if err := os.WriteFile(filepath.Join(natDir, "native_test.go"), []byte(natTestSrc), 0o644); err != nil {
		b.Fatal(err)
	}

	goTool := testenv.GoToolPath(b)
	mobBin := filepath.Join(root, "mob.test")
	natBin := filepath.Join(root, "nat.test")
	for _, pair := range [][2]string{{mobDir, mobBin}, {natDir, natBin}} {
		cmd := exec.CommandContext(b.Context(), goTool, "test", "-c", "-o", pair[1], ".")
		cmd.Dir = pair[0]
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK="+filepath.Join(root, "go.work"))
		if out, err := cmd.CombinedOutput(); err != nil {
			b.Fatalf("compile %s: %v\n%s", pair[0], err, out)
		}
	}

	runSubBench := func(bin, benchName string) {
		b.Run(benchName, func(b *testing.B) {
			cmd := exec.CommandContext(b.Context(), bin, "-test.run=^$", "-test.bench=^"+benchName+"$", "-test.benchtime=60ms", "-test.benchmem")
			out, err := cmd.CombinedOutput()
			if err != nil {
				b.Fatalf("%s failed: %v\n%s", benchName, err, out)
			}
			re := regexp.MustCompile(`Benchmark\S+\s+\d+\s+([\d.]+)\s+ns/op\s+(\d+)\s+B/op\s+(\d+)\s+allocs/op`)
			m := re.FindStringSubmatch(string(out))
			if m == nil {
				b.Fatalf("unparsed output:\n%s", out)
			}
			nsVal, _ := strconv.ParseFloat(m[1], 64)
			bVal, _ := strconv.ParseFloat(m[2], 64)
			aVal, _ := strconv.ParseFloat(m[3], 64)
			b.ReportMetric(nsVal, "wire-ns/op")
			b.ReportMetric(bVal, "wire-B/op")
			b.ReportMetric(aVal, "wire-allocs/op")
		})
	}

	for _, name := range []string{
		"BenchmarkMobileInt64_1024",
		"BenchmarkMobileFloat64_1024",
		"BenchmarkMobileInt_1024",
		"BenchmarkMobileBool_1024",
		"BenchmarkMobilePoints_256",
	} {
		runSubBench(mobBin, name)
	}
	for _, name := range []string{
		"BenchmarkNativeInt64_1024",
		"BenchmarkNativeFloat64_1024",
		"BenchmarkNativeInt_1024",
		"BenchmarkNativeBool_1024",
	} {
		runSubBench(natBin, name)
	}
}

func BenchmarkHostLanguageSliceCodecs(b *testing.B) {
	pkg, imports, s := loadBenchPkgAndNativeSchema(b)

	if pyBin, err := exec.LookPath("python3"); err == nil {
		art := generatePythonBindings(s)
		dir := b.TempDir()
		pkgPath := filepath.Join(dir, art.PkgDir)
		if err := os.MkdirAll(pkgPath, 0o755); err != nil {
			b.Fatal(err)
		}
		ffiSrc := strings.Replace(string(art.FfiPy), "LIB = _load_library()", "class _Stub:\n    def __getattr__(self, n):\n        return lambda *a, **k: 0\nLIB = _Stub()", 1)
		if err := os.WriteFile(filepath.Join(pkgPath, "_ffi.py"), []byte(ffiSrc), 0o644); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(pkgPath, "__init__.py"), art.InitPy, 0o644); err != nil {
			b.Fatal(err)
		}
		initText := string(art.InitPy)
		findPyCodec := func(fn string) string {
			idx := strings.Index(initText, "def "+fn+"(")
			if idx < 0 {
				b.Fatalf("python fn %s not found:\n%s", fn, initText)
			}
			m := regexp.MustCompile(`_enc_(\d+)\(`).FindStringSubmatch(initText[idx:])
			if m == nil {
				b.Fatalf("python _enc not found in %s", fn)
			}
			return m[1]
		}
		idI64 := findPyCodec("echo_int64")
		idF64 := findPyCodec("echo_float64")

		for _, tc := range []struct {
			name, id, expr string
		}{
			{"Python/Int64_1024", idI64, "[i * 7 - 500 for i in range(1024)]"},
			{"Python/Float64_1024", idF64, "[i * 0.25 for i in range(1024)]"},
		} {
			b.Run(tc.name, func(b *testing.B) {
				driver := fmt.Sprintf(`import sys, time
sys.path.insert(0, %q)
import %s as m
from %s import _ffi
data = %s
iters = 400
for _ in range(20):
    w = _ffi.WireWriter()
    m._enc_%s(w, data)
    out = m._dec_%s(_ffi.WireReader(bytes(w.finish())))
assert out == data
t0 = time.perf_counter_ns()
for _ in range(iters):
    w = _ffi.WireWriter()
    m._enc_%s(w, data)
    out = m._dec_%s(_ffi.WireReader(w.finish()))
t1 = time.perf_counter_ns()
print((t1 - t0) / iters)
`, dir, art.PkgDir, art.PkgDir, tc.expr, tc.id, tc.id, tc.id, tc.id)
				out, err := exec.CommandContext(b.Context(), pyBin, "-c", driver).CombinedOutput()
				if err != nil {
					b.Fatalf("python bench failed: %v\n%s", err, out)
				}
				nsVal, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				if err != nil {
					b.Fatalf("parse python ns %q: %v", out, err)
				}
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}

	if nodeBin, err := exec.LookPath("node"); err == nil {
		art := generateNodeJSBindings(s)
		dir := b.TempDir()
		stubAddon := filepath.Join(dir, "stub_addon.cjs")
		if err := os.WriteFile(stubAddon, []byte("module.exports = {};\n"), 0o644); err != nil {
			b.Fatal(err)
		}
		jsText := string(art.IndexJS)
		jsText += "\nmodule.exports._WireWriter = _WireWriter;\nmodule.exports._WireReader = _WireReader;\n"
		for _, m := range regexp.MustCompile(`function (_(?:enc|dec)\d+)\(`).FindAllStringSubmatch(jsText, -1) {
			jsText += fmt.Sprintf("module.exports.%s = %s;\n", m[1], m[1])
		}
		cjsPath := filepath.Join(dir, "index.cjs")
		if err := os.WriteFile(cjsPath, []byte(jsText), 0o644); err != nil {
			b.Fatal(err)
		}
		envMatch := regexp.MustCompile(`process\.env\.(LOGOS_[A-Z0-9_]+_ADDON)`).FindStringSubmatch(jsText)
		if envMatch == nil {
			b.Fatalf("node addon env var not found")
		}
		addonEnv := envMatch[1] + "=" + stubAddon

		findJSCodec := func(fn string) string {
			idx := strings.Index(jsText, "function "+fn+"(")
			if idx < 0 {
				b.Fatalf("js fn %s not found", fn)
			}
			m := regexp.MustCompile(`_enc(\d+)\(`).FindStringSubmatch(jsText[idx:])
			if m == nil {
				b.Fatalf("js _enc not found in %s", fn)
			}
			return m[1]
		}
		idI64 := findJSCodec("echoInt64")
		idF64 := findJSCodec("echoFloat64")

		for _, tc := range []struct {
			name, id, expr string
		}{
			{"NodeJS/Int64_1024", idI64, "Array.from({length: 1024}, (_, i) => BigInt(i * 7 - 500))"},
			{"NodeJS/Float64_1024", idF64, "Array.from({length: 1024}, (_, i) => i * 0.25)"},
		} {
			b.Run(tc.name, func(b *testing.B) {
				driver := fmt.Sprintf(`const m = require(%q);
const data = %s;
const iters = 2000;
for (let i = 0; i < 100; i++) {
  const w = new m._WireWriter();
  m._enc%s(w, data);
  const out = m._dec%s(new m._WireReader(w.finish()));
  if (out.length !== 1024 || out[17] !== data[17]) throw new Error("mismatch");
}
const t0 = process.hrtime.bigint();
for (let i = 0; i < iters; i++) {
  const w = new m._WireWriter();
  m._enc%s(w, data);
  const out = m._dec%s(new m._WireReader(w.finish()));
  if (out.length !== 1024) throw new Error("bad len");
}
const t1 = process.hrtime.bigint();
console.log(Number(t1 - t0) / iters);
`, cjsPath, tc.expr, tc.id, tc.id, tc.id, tc.id)
				cmd := exec.CommandContext(b.Context(), nodeBin, "-e", driver)
				cmd.Env = append(os.Environ(), addonEnv)
				out, err := cmd.CombinedOutput()
				if err != nil {
					b.Fatalf("node bench failed: %v\n%s", err, out)
				}
				nsVal, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				if err != nil {
					b.Fatalf("parse node ns %q: %v", out, err)
				}
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}

	if ccBin, err := exec.LookPath("gcc"); err == nil {
		art := generateCBindings(s)
		dir := b.TempDir()
		if err := os.WriteFile(filepath.Join(dir, art.HeaderName), art.Header, 0o644); err != nil {
			b.Fatal(err)
		}
		cSrc := string(art.Source)
		findCCodec := func(fn string) (string, string) {
			idx := strings.Index(cSrc, fn+"(")
			if idx < 0 {
				b.Fatalf("c fn %s not found", fn)
			}
			m := regexp.MustCompile(`c_enc_(\d+)\(&w`).FindStringSubmatch(cSrc[idx:])
			if m == nil {
				b.Fatalf("c_enc not found in %s", fn)
			}
			protoRe := regexp.MustCompile(`c_enc_` + m[1] + `\(c_wire_writer_t \*w, const (\S+) \*v\)`)
			pm := protoRe.FindStringSubmatch(cSrc)
			if pm == nil {
				b.Fatalf("c_enc_%s proto not found", m[1])
			}
			return m[1], pm[1]
		}
		idI64, tyI64 := findCCodec(s.CPrefix + "_echo_int64")
		idF64, tyF64 := findCCodec(s.CPrefix + "_echo_float64")

		var stubs strings.Builder
		for _, m := range regexp.MustCompile(`extern [^\n]+;`).FindAllString(cSrc, -1) {
			sig := strings.TrimSuffix(strings.TrimPrefix(m, "extern "), ";")
			if strings.HasPrefix(sig, "void ") {
				stubs.WriteString(sig + " {}\n")
			} else {
				stubs.WriteString(sig + " { return 0; }\n")
			}
		}
		benchMain := fmt.Sprintf(`
#include <stdio.h>
#include <time.h>
%s
static double bench_i64(void) {
	int64_t raw[1024];
	for (int i = 0; i < 1024; i++) raw[i] = (int64_t)i * 7 - 500;
	%s in_s = { raw, 1024 };
	const int iters = 20000;
	struct timespec t0, t1;
	clock_gettime(CLOCK_MONOTONIC, &t0);
	for (int it = 0; it < iters; it++) {
		uint8_t stack[1024];
		c_wire_writer_t w;
		c_w_init(&w, stack, sizeof(stack));
		if (!c_enc_%s(&w, &in_s)) return -1;
		c_wire_reader_t r = { w.data, w.len, 0 };
		%s out_s = { NULL, 0 };
		if (!c_dec_%s(&r, &out_s) || out_s.len != 1024 || out_s.data[17] != raw[17]) return -2;
		free(out_s.data);
		c_w_free(&w);
	}
	clock_gettime(CLOCK_MONOTONIC, &t1);
	double ns = (double)(t1.tv_sec - t0.tv_sec) * 1e9 + (double)(t1.tv_nsec - t0.tv_nsec);
	return ns / iters;
}
static double bench_f64(void) {
	double raw[1024];
	for (int i = 0; i < 1024; i++) raw[i] = (double)i * 0.25;
	%s in_s = { raw, 1024 };
	const int iters = 20000;
	struct timespec t0, t1;
	clock_gettime(CLOCK_MONOTONIC, &t0);
	for (int it = 0; it < iters; it++) {
		uint8_t stack[1024];
		c_wire_writer_t w;
		c_w_init(&w, stack, sizeof(stack));
		if (!c_enc_%s(&w, &in_s)) return -1;
		c_wire_reader_t r = { w.data, w.len, 0 };
		%s out_s = { NULL, 0 };
		if (!c_dec_%s(&r, &out_s) || out_s.len != 1024 || out_s.data[17] != raw[17]) return -2;
		free(out_s.data);
		c_w_free(&w);
	}
	clock_gettime(CLOCK_MONOTONIC, &t1);
	double ns = (double)(t1.tv_sec - t0.tv_sec) * 1e9 + (double)(t1.tv_nsec - t0.tv_nsec);
	return ns / iters;
}
int main(int argc, char **argv) {
	double v = (argc > 1 && argv[1][0] == 'f') ? bench_f64() : bench_i64();
	if (v < 0) return 1;
	printf("%%.2f\n", v);
	return 0;
}
`, stubs.String(), tyI64, idI64, tyI64, idI64, tyF64, idF64, tyF64, idF64)
		fullC := filepath.Join(dir, "bench.c")
		if err := os.WriteFile(fullC, []byte("#define _POSIX_C_SOURCE 200809L\n"+cSrc+"\n"+benchMain), 0o644); err != nil {
			b.Fatal(err)
		}
		binPath := filepath.Join(dir, "cbench")
		if out, err := exec.CommandContext(b.Context(), ccBin, "-O2", "-std=c11", "-I", dir, fullC, "-o", binPath).CombinedOutput(); err != nil {
			b.Fatalf("gcc compile failed: %v\n%s", err, out)
		}
		for _, tc := range [][2]string{{"C11/Int64_1024", "i"}, {"C11/Float64_1024", "f"}} {
			b.Run(tc[0], func(b *testing.B) {
				out, err := exec.CommandContext(b.Context(), binPath, tc[1]).CombinedOutput()
				if err != nil {
					b.Fatalf("cbench failed: %v\n%s", err, out)
				}
				nsVal, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}

	if cxxBin, err := exec.LookPath("g++"); err == nil {
		art := generateCppBindings(s)
		dir := b.TempDir()
		if err := os.WriteFile(filepath.Join(dir, art.HeaderName), art.Header, 0o644); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, art.CHeaderName), art.CHeader, 0o644); err != nil {
			b.Fatal(err)
		}
		hpp := string(art.Header)
		nsMatch := regexp.MustCompile(`namespace logos::([A-Za-z0-9_]+) \{\n+namespace detail \{`).FindStringSubmatch(hpp)
		if nsMatch == nil {
			b.Fatalf("cpp namespace not found")
		}
		cppNS := nsMatch[1]
		findCppCodec := func(fn string) string {
			idx := strings.Index(hpp, "try_"+fn+"(")
			if idx < 0 {
				b.Fatalf("cpp try_%s not found", fn)
			}
			m := regexp.MustCompile(`detail::enc_(\d+)\(w`).FindStringSubmatch(hpp[idx:])
			if m == nil {
				b.Fatalf("cpp detail::enc not found in %s", fn)
			}
			return m[1]
		}
		idI64 := findCppCodec("echo_int64")
		idF64 := findCppCodec("echo_float64")

		cppMain := fmt.Sprintf(`#include %q
#include <chrono>
#include <cstdio>
#include <vector>

int main(int argc, char** argv) {
	const int iters = 20000;
	if (argc > 1 && argv[1][0] == 'f') {
		std::vector<double> data(1024);
		for (int i = 0; i < 1024; ++i) data[i] = i * 0.25;
		auto t0 = std::chrono::steady_clock::now();
		for (int it = 0; it < iters; ++it) {
			uint8_t stack[1024];
			logos::ffi::WireWriter w(stack, sizeof(stack));
			if (!logos::%s::detail::enc_%s(w, data)) return 1;
			logos::ffi::WireReader r(w.data(), w.size());
			std::vector<double> out;
			if (!logos::%s::detail::dec_%s(r, out) || out.size() != 1024 || out[17] != data[17]) return 2;
		}
		auto t1 = std::chrono::steady_clock::now();
		double ns = std::chrono::duration<double, std::nano>(t1 - t0).count() / iters;
		std::printf("%%.2f\n", ns);
	} else {
		std::vector<int64_t> data(1024);
		for (int i = 0; i < 1024; ++i) data[i] = static_cast<int64_t>(i) * 7 - 500;
		auto t0 = std::chrono::steady_clock::now();
		for (int it = 0; it < iters; ++it) {
			uint8_t stack[1024];
			logos::ffi::WireWriter w(stack, sizeof(stack));
			if (!logos::%s::detail::enc_%s(w, data)) return 1;
			logos::ffi::WireReader r(w.data(), w.size());
			std::vector<int64_t> out;
			if (!logos::%s::detail::dec_%s(r, out) || out.size() != 1024 || out[17] != data[17]) return 2;
		}
		auto t1 = std::chrono::steady_clock::now();
		double ns = std::chrono::duration<double, std::nano>(t1 - t0).count() / iters;
		std::printf("%%.2f\n", ns);
	}
	return 0;
}
`, art.HeaderName, cppNS, idF64, cppNS, idF64, cppNS, idI64, cppNS, idI64)
		cppPath := filepath.Join(dir, "bench.cpp")
		if err := os.WriteFile(cppPath, []byte(cppMain), 0o644); err != nil {
			b.Fatal(err)
		}
		binPath := filepath.Join(dir, "cppbench")
		if out, err := exec.CommandContext(b.Context(), cxxBin, "-O2", "-std=c++20", "-I", dir, cppPath, "-o", binPath).CombinedOutput(); err != nil {
			b.Fatalf("g++ compile failed: %v\n%s", err, out)
		}
		for _, tc := range [][2]string{{"CPP20/Int64_1024", "i"}, {"CPP20/Float64_1024", "f"}} {
			b.Run(tc[0], func(b *testing.B) {
				out, err := exec.CommandContext(b.Context(), binPath, tc[1]).CombinedOutput()
				if err != nil {
					b.Fatalf("cppbench failed: %v\n%s", err, out)
				}
				nsVal, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}

	if rustcBin, err := exec.LookPath("rustc"); err == nil {
		art := generateRustBindings(s, "shared")
		dir := b.TempDir()
		libRs := string(art.LibRs)
		findRustCodec := func(fn string) string {
			idx := strings.Index(libRs, "pub fn "+fn+"(")
			if idx < 0 {
				b.Fatalf("rust fn %s not found", fn)
			}
			m := regexp.MustCompile(`codecs::enc_(\d+)\(`).FindStringSubmatch(libRs[idx:])
			if m == nil {
				b.Fatalf("rust codecs::enc not found in %s", fn)
			}
			return m[1]
		}
		idI64 := findRustCodec("echo_int64")
		idF64 := findRustCodec("echo_float64")

		extStart := strings.Index(libRs, "mod ffi_sys {")
		extEnd := strings.Index(libRs[extStart:], "\n}\n")
		extBlock := libRs[extStart : extStart+extEnd+3]
		var stubMod strings.Builder
		stubMod.WriteString("mod ffi_sys {\n")
		for _, m := range regexp.MustCompile(`pub\(super\) fn ([A-Za-z0-9_]+)\(([^)]*)\)(?:\s*->\s*([^;]+))?;`).FindAllStringSubmatch(extBlock, -1) {
			retPart := ""
			bodyPart := "{}"
			if strings.TrimSpace(m[3]) != "" {
				retPart = " -> " + strings.TrimSpace(m[3])
				bodyPart = "{ 0 }"
			}
			fmt.Fprintf(&stubMod, "    #[allow(unused)] pub(super) unsafe fn %s(%s)%s %s\n", m[1], m[2], retPart, bodyPart)
		}
		stubMod.WriteString("}\n")
		standaloneRs := libRs[:extStart] + stubMod.String() + libRs[extStart+extEnd+3:] + fmt.Sprintf(`
fn main() {
    let arg = std::env::args().nth(1).unwrap_or_default();
    let iters = 20_000usize;
    if arg == "f" {
        let data: Vec<f64> = (0..1024).map(|i| (i as f64) * 0.25).collect();
        let t0 = std::time::Instant::now();
        for _ in 0..iters {
            let mut w = ffi_rt::WireWriter::new();
            assert!(codecs::enc_%s(&mut w, &data));
            let mut r = ffi_rt::WireReader::new(w.as_slice());
            let out = codecs::dec_%s(&mut r).unwrap();
            assert_eq!(out.len(), 1024);
            std::hint::black_box(out);
        }
        println!("{:.2}", t0.elapsed().as_nanos() as f64 / iters as f64);
    } else {
        let data: Vec<i64> = (0..1024).map(|i| (i as i64) * 7 - 500).collect();
        let t0 = std::time::Instant::now();
        for _ in 0..iters {
            let mut w = ffi_rt::WireWriter::new();
            assert!(codecs::enc_%s(&mut w, &data));
            let mut r = ffi_rt::WireReader::new(w.as_slice());
            let out = codecs::dec_%s(&mut r).unwrap();
            assert_eq!(out.len(), 1024);
            std::hint::black_box(out);
        }
        println!("{:.2}", t0.elapsed().as_nanos() as f64 / iters as f64);
    }
}
`, idF64, idF64, idI64, idI64)
		rsPath := filepath.Join(dir, "bench.rs")
		if err := os.WriteFile(rsPath, []byte(standaloneRs), 0o644); err != nil {
			b.Fatal(err)
		}
		binPath := filepath.Join(dir, "rsbench")
		if out, err := exec.CommandContext(b.Context(), rustcBin, "-O", "--edition=2021", rsPath, "-o", binPath).CombinedOutput(); err != nil {
			b.Fatalf("rustc compile failed: %v\n%s", err, out)
		}
		for _, tc := range [][2]string{{"Rust/Int64_1024", "i"}, {"Rust/Float64_1024", "f"}} {
			b.Run(tc[0], func(b *testing.B) {
				out, err := exec.CommandContext(b.Context(), binPath, tc[1]).CombinedOutput()
				if err != nil {
					b.Fatalf("rsbench failed: %v\n%s", err, out)
				}
				nsVal, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}

	mobSchema, err := buildSchema(&loadedPackage{
		importPath: "example.com/slicebench",
		pkg:        pkg,
		importer:   imports,
	})
	if err != nil {
		b.Fatalf("buildSchema: %v", err)
	}

	if swiftcBin, err := exec.LookPath("swiftc"); err == nil {
		sw := string(generateSwift(mobSchema, "LogosBenchFFI", "LogosBench", mobileProfileNone))
		stubs := `private func LogosBench_Call(_ op: Int32, _ token: Int64, _ inPtr: UnsafeMutableRawPointer?, _ inLen: Int32, _ outLen: UnsafeMutablePointer<Int32>?) -> UnsafeMutableRawPointer? { outLen?.pointee = 0; return nil }
private func LogosBench_Free(_ ptr: UnsafeMutableRawPointer?) {}
private func LogosBench_ZeroFree(_ ptr: UnsafeMutableRawPointer?, _ len: Int32) {}`
		sw = strings.Replace(sw, "import LogosBenchFFI", stubs, 1)
		findSwID := func(ty string) string {
			m := regexp.MustCompile(`private func _logosEnc(\d+)\(_ w: inout _LogosWriter, _ v: ` + regexp.QuoteMeta(ty) + `\)`).FindStringSubmatch(sw)
			if m == nil {
				b.Fatalf("swift codec for %s not found", ty)
			}
			return m[1]
		}
		idI64 := findSwID("[Int64]")
		idF64 := findSwID("[Double]")
		driver := fmt.Sprintf(`
@main
struct SwiftSliceBench {
    static func main() throws {
        let mode = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "i"
        let iters = 10000
        if mode == "f" {
            let data = (0..<1024).map { Double($0) * 0.25 }
            for _ in 0..<200 {
                var w = _LogosWriter()
                try _logosEnc%[2]s(&w, data)
                let out = try _logosDec%[2]s(_LogosReader(w.bytes))
                precondition(out.count == 1024)
            }
            let t0 = DispatchTime.now().uptimeNanoseconds
            for _ in 0..<iters {
                var w = _LogosWriter()
                try _logosEnc%[2]s(&w, data)
                let out = try _logosDec%[2]s(_LogosReader(w.bytes))
                precondition(out.count == 1024)
            }
            let t1 = DispatchTime.now().uptimeNanoseconds
            print(Double(t1 - t0) / Double(iters))
        } else {
            let data = (0..<1024).map { Int64($0) * 7 - 500 }
            for _ in 0..<200 {
                var w = _LogosWriter()
                try _logosEnc%[1]s(&w, data)
                let out = try _logosDec%[1]s(_LogosReader(w.bytes))
                precondition(out.count == 1024)
            }
            let t0 = DispatchTime.now().uptimeNanoseconds
            for _ in 0..<iters {
                var w = _LogosWriter()
                try _logosEnc%[1]s(&w, data)
                let out = try _logosDec%[1]s(_LogosReader(w.bytes))
                precondition(out.count == 1024)
            }
            let t1 = DispatchTime.now().uptimeNanoseconds
            print(Double(t1 - t0) / Double(iters))
        }
    }
}
`, idI64, idF64)
		dir := b.TempDir()
		swPath := filepath.Join(dir, "bench.swift")
		binPath := filepath.Join(dir, "swiftbench")
		if err := os.WriteFile(swPath, []byte(sw+driver), 0o644); err != nil {
			b.Fatal(err)
		}
		if out, err := exec.CommandContext(b.Context(), swiftcBin, "-parse-as-library", "-O", swPath, "-o", binPath).CombinedOutput(); err != nil {
			b.Fatalf("swiftc compile failed: %v\n%s", err, out)
		}
		for _, tc := range [][2]string{{"Swift/Int64_1024", "i"}, {"Swift/Float64_1024", "f"}} {
			b.Run(tc[0], func(b *testing.B) {
				out, err := exec.CommandContext(b.Context(), binPath, tc[1]).CombinedOutput()
				if err != nil {
					b.Fatalf("swiftbench failed: %v\n%s", err, out)
				}
				nsVal, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}

	kotlincBin, errK := exec.LookPath("kotlinc")
	javaBin, errJ := exec.LookPath("java")
	if errK == nil && errJ == nil {
		kt := string(generateKotlin(mobSchema, "com.example.slicebench", "logosslicebench"))
		findKtID := func(ty string) string {
			m := regexp.MustCompile(`private fun _logosEnc(\d+)\(w: _LogosWriter, v: ` + regexp.QuoteMeta(ty) + `\)`).FindStringSubmatch(kt)
			if m == nil {
				b.Fatalf("kotlin codec for %s not found", ty)
			}
			return m[1]
		}
		idI64 := findKtID("List<Long>")
		idF64 := findKtID("List<Double>")
		driver := fmt.Sprintf(`
fun main(args: Array<String>) {
    val mode = if (args.isNotEmpty()) args[0] else "i"
    val iters = 10000
    if (mode == "f") {
        val data = List(1024) { it * 0.25 }
        repeat(1000) {
            val w = _LogosWriter()
            _logosEnc%[2]s(w, data)
            val out = _logosDec%[2]s(_LogosReader(w.bytes()))
            check(out.size == 1024)
        }
        val t0 = System.nanoTime()
        repeat(iters) {
            val w = _LogosWriter()
            _logosEnc%[2]s(w, data)
            val out = _logosDec%[2]s(_LogosReader(w.bytes()))
            check(out.size == 1024)
        }
        val t1 = System.nanoTime()
        println((t1 - t0).toDouble() / iters.toDouble())
    } else {
        val data = List(1024) { it.toLong() * 7L - 500L }
        repeat(1000) {
            val w = _LogosWriter()
            _logosEnc%[1]s(w, data)
            val out = _logosDec%[1]s(_LogosReader(w.bytes()))
            check(out.size == 1024)
        }
        val t0 = System.nanoTime()
        repeat(iters) {
            val w = _LogosWriter()
            _logosEnc%[1]s(w, data)
            val out = _logosDec%[1]s(_LogosReader(w.bytes()))
            check(out.size == 1024)
        }
        val t1 = System.nanoTime()
        println((t1 - t0).toDouble() / iters.toDouble())
    }
}
`, idI64, idF64)
		dir := b.TempDir()
		ktPath := filepath.Join(dir, "Bindings.kt")
		jarPath := filepath.Join(dir, "ktbench.jar")
		if err := os.WriteFile(ktPath, []byte(kt+driver), 0o644); err != nil {
			b.Fatal(err)
		}
		if out, err := exec.CommandContext(b.Context(), kotlincBin, ktPath, "-include-runtime", "-d", jarPath).CombinedOutput(); err != nil {
			b.Fatalf("kotlinc compile failed: %v\n%s", err, out)
		}
		for _, tc := range [][2]string{{"Kotlin/Int64_1024", "i"}, {"Kotlin/Float64_1024", "f"}} {
			b.Run(tc[0], func(b *testing.B) {
				out, err := exec.CommandContext(b.Context(), javaBin, "-jar", jarPath, tc[1]).CombinedOutput()
				if err != nil {
					b.Fatalf("ktbench failed: %v\n%s", err, out)
				}
				nsVal, _ := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
				b.ReportMetric(nsVal, "wire-ns/op")
			})
		}
	}
}

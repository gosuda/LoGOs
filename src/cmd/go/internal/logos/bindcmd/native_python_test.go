// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"encoding/binary"
	"go/importer"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func TestPythonCodegenCollisionsAndUnionWrappers(t *testing.T) {
	const src = `package p

type GoError struct {
	From string
	Def  int32
}

type Email string
type Phone string
type Contact interface{}

func Import(in GoError) Contact { return Email(in.From) }
`
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	facts, err := parseLogosFacts([]byte("logos-facts 3\nunionmember Contact 0000 example.com/p.Email\nunionmember Contact 0001 example.com/p.Phone\n"))
	if err != nil {
		t.Fatal(err)
	}
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, map[string]*logosPkgFacts{bound.Path(): facts}, "")
	if err != nil {
		t.Fatal(err)
	}
	art := generatePythonBindings(s)
	initPy := string(art.InitPy)
	for _, want := range []string{
		"class GoError:",
		"from_: str",
		"def_: int",
		"class Contact_Email:",
		"class Contact_Phone:",
		"Contact: TypeAlias = Contact_Email | Contact_Phone",
		"def import_(in_: GoError) -> Contact:",
	} {
		if !strings.Contains(initPy, want) {
			t.Errorf("Python __init__.py missing %q:\n%s", want, initPy)
		}
	}
	if strings.Contains(initPy, "GoError = _ffi.GoError") {
		t.Errorf("Python __init__.py overwrote user GoError class:\n%s", initPy)
	}
}

func TestPythonCodegenDocumentsUTF8StringBoundary(t *testing.T) {
	s := pythonTestSchema(t, `package p
func Echo(s string) string { return s }
`)
	ffiPy := string(generatePythonBindings(s).FfiPy)
	for _, want := range []string{
		"Go strings are exposed as UTF-8 Python",
		"non-UTF-8 string",
		`raise WireError("invalid UTF-8 string") from exc`,
	} {
		if !strings.Contains(ffiPy, want) {
			t.Fatalf("Python _ffi.py missing UTF-8 string compatibility contract %q:\n%s", want, ffiPy)
		}
	}
}

func pythonTestSchema(t *testing.T, src string) *nativeSchema {
	t.Helper()
	imports := importer.Default()
	bound := checkSource(t, imports, src)
	s, err := extractNativeSchema(bound, sourceImporter{imports, bound}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPythonCodegenAllocatesPublicAndLocalNames(t *testing.T) {
	const src = `package p

type FooBar struct { A int32 }
type Foo_Bar struct { B int32 }

func UseFooBar(x FooBar) int32 { return x.A }
func UseFoo_Bar(x Foo_Bar) int32 { return x.B }
func Load() int32 { return 1 }
func LoadAsync() int32 { return 2 }
func Asyncio() int32 { return 3 }
func Ctypes() int32 { return 4 }
func Int() int32 { return 5 }
func Collision(emsg int32, fastOut int32, st int32) int32 { return emsg + fastOut + st }
func PayloadFn(payload string) string { return payload }
`
	s := pythonTestSchema(t, src)
	initPy := string(generatePythonBindings(s).InitPy)

	for _, want := range []string{
		"class FooBar:",
		"class FooBar_2:",
		"def use_foo_bar(x: FooBar) -> int:",
		"def use_foo_bar_2(x: FooBar_2) -> int:",
		"def collision(emsg_fn: int, fast_out_fn: int, st_fn: int) -> int:",
		"_ffi.check_int(emsg_fn, -2147483648, 2147483647)",
		"_ffi.check_int(fast_out_fn, -2147483648, 2147483647)",
		"_ffi.check_int(st_fn, -2147483648, 2147483647)",
	} {
		if !strings.Contains(initPy, want) {
			t.Errorf("Python __init__.py missing %q:\n%s", want, initPy)
		}
	}
	payloadParam := regexp.MustCompile(`(?m)^def payload_fn\((payload[A-Za-z0-9_]*): str\)`).FindStringSubmatch(initPy)
	if len(payloadParam) != 2 || payloadParam[1] == "payload_fn" {
		t.Fatalf("PayloadFn parameter allocation hides its synchronous binding: %v\n%s", payloadParam, initPy)
	}
	asyncCall := "asyncio.to_thread(payload_fn, " + payloadParam[1] + ")"
	if !strings.Contains(initPy, asyncCall) {
		t.Errorf("PayloadFn async wrapper does not call the synchronous binding through a distinct parameter; want %q:\n%s", asyncCall, initPy)
	}

	for _, forbidden := range []string{
		"\ndef asyncio(", "\ndef ctypes(", "\ndef int(",
		"\nasync def asyncio(", "\nasync def ctypes(", "\nasync def int(",
	} {
		if strings.Contains(initPy, forbidden) {
			t.Errorf("Python __init__.py shadows a runtime dependency with %q:\n%s", forbidden, initPy)
		}
	}

	defRE := regexp.MustCompile(`(?m)^(?:async )?def (load[A-Za-z0-9_]*)\(`)
	var loadDefs []string
	seen := map[string]bool{}
	for _, m := range defRE.FindAllStringSubmatch(initPy, -1) {
		if seen[m[1]] {
			t.Errorf("duplicate generated Python definition %q:\n%s", m[1], initPy)
		}
		seen[m[1]] = true
		loadDefs = append(loadDefs, m[1])
	}
	if len(loadDefs) != 4 {
		t.Errorf("Load/LoadAsync generated %d definitions %v, want 4:\n%s", len(loadDefs), loadDefs, initPy)
	}
}

func TestPythonWheelUsesBundledPlatformTag(t *testing.T) {
	const src = `package p
func Answer() int32 { return 42 }
`
	s := pythonTestSchema(t, src)
	art := generatePythonBindingsForTarget(s, "linux", "amd64")
	if len(art.SetupPy) == 0 || !strings.Contains(string(art.SetupPy), "linux_x86_64") {
		t.Fatalf("shared Python artifacts lack linux_x86_64 setup hook: %q", art.SetupPy)
	}
	if got := pythonWheelPlatform("linux", "loong64"); got != "linux_loongarch64" {
		t.Fatalf("linux/loong64 wheel tag = %q, want linux_loongarch64", got)
	}
	if got := pythonWheelPlatform("freebsd", "amd64"); got != "" {
		t.Fatalf("freebsd/amd64 wheel tag = %q, want no guessed release-qualified tag", got)
	}
	compressed := "manylinux_2_17_x86_64.manylinux2014_x86_64"
	if got, err := normalizePythonWheelPlatform(compressed); err == nil || !strings.Contains(err.Error(), "compressed tag list") {
		t.Fatalf("compressed wheel platform = %q, %v; want compressed tag list diagnostic", got, err)
	}
	if got, err := normalizePythonWheelPlatform("freebsd_14_2_RELEASE_amd64"); err != nil || got != "freebsd_14_2_release_amd64" {
		t.Fatalf("FreeBSD wheel platform = %q, %v; want normalized release tag", got, err)
	}
	if strings.Contains(string(generatePythonBindings(s).PyProjectToml), `"*.so"`) {
		t.Fatal("source Python package data includes prebuilt shared libraries")
	}
	override := generatePythonBindingsForWheelTag(s, "freebsd_14_2_release_amd64")
	if !strings.Contains(string(override.SetupPy), "freebsd_14_2_release_amd64") {
		t.Fatalf("explicit FreeBSD platform tag missing from setup hook: %q", override.SetupPy)
	}
	if len(generatePythonBindings(s).SetupPy) != 0 {
		t.Fatal("source-only Python artifacts must stay platform independent")
	}

	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	check := exec.CommandContext(t.Context(), pyBin, "-c", "import setuptools, wheel")
	if out, err := check.CombinedOutput(); err != nil {
		t.Skipf("setuptools/wheel unavailable: %v\n%s", err, out)
	}

	root := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	write("pyproject.toml", art.PyProjectToml)
	write("setup.py", art.SetupPy)
	write(filepath.Join(art.PkgDir, "__init__.py"), art.InitPy)
	write(filepath.Join(art.PkgDir, "_ffi.py"), art.FfiPy)
	write(filepath.Join(art.PkgDir, "py.typed"), art.PyTyped)

	cmd := exec.CommandContext(t.Context(), pyBin, "setup.py", "bdist_wheel", "-d", "dist")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building generated wheel failed: %v\n%s", err, out)
	}
	matches, err := filepath.Glob(filepath.Join(root, "dist", "*-none-linux_x86_64.whl"))
	if err != nil || len(matches) != 1 {
		universal, _ := filepath.Glob(filepath.Join(root, "dist", "*-any.whl"))
		t.Fatalf("platform wheel matches=%v universal=%v err=%v", matches, universal, err)
	}
}

func TestPythonDistributionNameTrimsKeywordPrefix(t *testing.T) {
	s := pythonTestSchema(t, `package p
func Answer() int32 { return 42 }
`)
	s.CPrefix = "class"
	pyproject := string(generatePythonBindings(s).PyProjectToml)
	if !strings.Contains(pyproject, `name = "class"`) || strings.Contains(pyproject, `name = "class-"`) {
		t.Fatalf("keyword-prefixed distribution name is invalid:\n%s", pyproject)
	}
}

func writeMachOBuildVersion(t *testing.T, major, minor uint32) string {
	t.Helper()
	var b bytes.Buffer
	for _, v := range []uint32{
		0xfeedfacf, 0x0100000c, 3, 6,
		1, 24, 0, 0,
		0x32, 24, 1, major<<16 | minor<<8, major<<16 | minor<<8, 0,
	} {
		if err := binary.Write(&b, binary.LittleEndian, v); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "libsample.dylib")
	if err := os.WriteFile(path, b.Bytes(), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPythonWheelReadsMacOSDeploymentTarget(t *testing.T) {
	lib := writeMachOBuildVersion(t, 14, 2)
	built := &nativeBuildOutput{libPath: lib, goos: "darwin", goarch: "arm64"}
	got, err := pythonWheelPlatformForLibrary(built)
	if err != nil || got != "macosx_15_0_arm64" {
		t.Fatalf("macOS wheel platform = %q, %v; want conservative installable macosx_15_0_arm64", got, err)
	}

	lib = writeMachOBuildVersion(t, 14, 0)
	built = &nativeBuildOutput{libPath: lib, goos: "darwin", goarch: "arm64"}
	got, err = pythonWheelPlatformForLibrary(built)
	if err != nil || got != "macosx_14_0_arm64" {
		t.Fatalf("minor-zero macOS wheel platform = %q, %v; want macosx_14_0_arm64", got, err)
	}

	badLib := filepath.Join(t.TempDir(), "libsample.dylib")
	if err := os.WriteFile(badLib, []byte("not mach-o"), 0o666); err != nil {
		t.Fatal(err)
	}
	bad := &nativeBuildOutput{libPath: badLib, goos: "darwin", goarch: "amd64"}
	if got, err := pythonWheelPlatformForLibrary(bad); err == nil || !strings.Contains(err.Error(), "-python-platform") {
		t.Fatalf("indeterminate macOS wheel platform = %q, %v; want -python-platform diagnostic", got, err)
	}
}

func TestCheckGeneratedWritableScopesNodeManifestMarker(t *testing.T) {
	dir := t.TempDir()
	setup := filepath.Join(dir, "setup.py")
	if err := os.WriteFile(setup, []byte("# user script mentioning \"_logosBindGenerated\"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := checkGeneratedWritable(setup, []byte("# Code generated by logos bind. DO NOT EDIT.\n")); err == nil || !strings.Contains(err.Error(), "not owned by logos bind") {
		t.Fatalf("setup.py ownership error = %v, want logos bind ownership rejection", err)
	}

	manifest := filepath.Join(dir, "package.json")
	if err := os.WriteFile(manifest, []byte(`{"name":"sample","_logosBindGenerated":true}`), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := checkGeneratedWritable(manifest, []byte(`{"name":"sample","_logosBindGenerated":true}`)); err != nil {
		t.Fatalf("generated package.json marker was not accepted: %v", err)
	}
}

func TestWritePythonSharedRejectsUserSetupBeforeWriting(t *testing.T) {
	s := pythonTestSchema(t, `package p
func Answer() int32 { return 42 }
`)
	out := t.TempDir()
	customSetup := "# custom user setup\n"
	if err := os.WriteFile(filepath.Join(out, "setup.py"), []byte(customSetup), 0o666); err != nil {
		t.Fatal(err)
	}
	customProject := "# custom user project\n"
	if err := os.WriteFile(filepath.Join(out, "pyproject.toml"), []byte(customProject), 0o666); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(t.TempDir(), "libsample.so")
	if err := os.WriteFile(lib, []byte("native library"), 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{libPath: lib, libName: filepath.Base(lib), goos: "linux", goarch: "amd64", bridge: []byte("package bridge\n")}
	if err := writePythonTarget(out, "shared", s, built); err == nil || !strings.Contains(err.Error(), "not owned by logos bind") {
		t.Fatalf("shared regeneration error = %v, want ownership diagnostic", err)
	}
	for name, want := range map[string]string{"setup.py": customSetup, "pyproject.toml": customProject} {
		data, err := os.ReadFile(filepath.Join(out, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s changed despite ownership rejection: err=%v data=%q", name, err, data)
		}
	}
}

func TestWritePythonSharedRejectsUserSetupWithPackageMarker(t *testing.T) {
	s := pythonTestSchema(t, `package p
func Answer() int32 { return 42 }
`)
	out := t.TempDir()
	customSetup := "# custom user setup\nmarker = \"_logosBindGenerated\"\n"
	if err := os.WriteFile(filepath.Join(out, "setup.py"), []byte(customSetup), 0o666); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(t.TempDir(), "libsample.so")
	if err := os.WriteFile(lib, []byte("native library"), 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{libPath: lib, libName: filepath.Base(lib), goos: "linux", goarch: "amd64", bridge: []byte("package bridge\n")}
	if err := writePythonTarget(out, "shared", s, built); err == nil || !strings.Contains(err.Error(), "not owned by logos bind") {
		t.Fatalf("shared regeneration error = %v, want ownership diagnostic", err)
	}
	data, err := os.ReadFile(filepath.Join(out, "setup.py"))
	if err != nil || string(data) != customSetup {
		t.Fatalf("setup.py changed despite ownership rejection: err=%v data=%q", err, data)
	}
}

func TestWritePythonRejectsHandwrittenPyProject(t *testing.T) {
	s := pythonTestSchema(t, "package p\nfunc Answer() int32 { return 42 }\n")
	out := t.TempDir()
	handwritten := []byte("[project]\nname = \"handwritten\"\n")
	pyproject := filepath.Join(out, "pyproject.toml")
	if err := os.WriteFile(pyproject, handwritten, 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{goos: "linux", goarch: "amd64", bridge: []byte("// Code generated by logos bind. DO NOT EDIT.\npackage main\n")}
	if err := writePythonTarget(out, "source", s, built); err == nil || !strings.Contains(err.Error(), "clean output directory") {
		t.Fatalf("source regeneration error = %v, want clean output directory diagnostic", err)
	}
	data, err := os.ReadFile(pyproject)
	if err != nil || string(data) != string(handwritten) {
		t.Fatalf("handwritten pyproject.toml changed: err=%v data=%q", err, data)
	}
	pkgOut := filepath.Join(out, generatePythonBindings(s).PkgDir)
	if _, err := os.Stat(filepath.Join(pkgOut, "__init__.py")); !os.IsNotExist(err) {
		t.Fatalf("package files were written before rejecting handwritten pyproject.toml: %v", err)
	}
}

func TestWritePythonRegenerationAllowsGeneratedAndIdentical(t *testing.T) {
	s := pythonTestSchema(t, "package p\nfunc Answer() int32 { return 42 }\n")
	out := t.TempDir()
	built := &nativeBuildOutput{goos: "linux", goarch: "amd64", bridge: []byte("// Code generated by logos bind. DO NOT EDIT.\npackage main\n")}
	if err := writePythonTarget(out, "source", s, built); err != nil {
		t.Fatal(err)
	}
	if err := writePythonTarget(out, "source", s, built); err != nil {
		t.Fatalf("identical source regeneration (including empty py.typed) failed: %v", err)
	}
	art := generatePythonBindings(s)
	initPath := filepath.Join(out, art.PkgDir, "__init__.py")
	edited, err := os.ReadFile(initPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(initPath, append(edited, []byte("# local edit below the generated header\n")...), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := writePythonTarget(out, "source", s, built); err != nil {
		t.Fatalf("source regeneration over generated __init__.py failed: %v", err)
	}
	data, err := os.ReadFile(initPath)
	if err != nil || string(data) != string(art.InitPy) {
		t.Fatalf("regenerated __init__.py = %q, want generated content: err=%v", data, err)
	}
	typed, err := os.ReadFile(filepath.Join(out, art.PkgDir, "py.typed"))
	if err != nil || len(typed) != 0 {
		t.Fatalf("py.typed = %q err=%v, want empty", typed, err)
	}
}

func TestWritePythonSharedRejectsUnknownWheelPlatform(t *testing.T) {
	if runtime.GOOS == "freebsd" && runtime.GOARCH == "amd64" {
		t.Skip("host matches the indeterminate target")
	}
	s := pythonTestSchema(t, `package p
func Answer() int32 { return 42 }
`)
	built := &nativeBuildOutput{goos: "freebsd", goarch: "amd64", bridge: []byte("package bridge\n")}
	if err := writePythonTarget(t.TempDir(), "shared", s, built); err == nil || !strings.Contains(err.Error(), "-python-platform") {
		t.Fatalf("shared FreeBSD binding error = %v, want -python-platform diagnostic", err)
	}
}

func TestWritePythonSourceRemovesOnlyGeneratedSetup(t *testing.T) {
	s := pythonTestSchema(t, `package p
func Answer() int32 { return 42 }
`)
	for _, generated := range []bool{true, false} {
		t.Run(map[bool]string{true: "generated", false: "user"}[generated], func(t *testing.T) {
			out := t.TempDir()
			setup := "# custom user setup\n"
			if generated {
				setup = "# Code generated by logos bind. DO NOT EDIT.\n"
			}
			if err := os.WriteFile(filepath.Join(out, "setup.py"), []byte(setup), 0o666); err != nil {
				t.Fatal(err)
			}
			built := &nativeBuildOutput{goos: "linux", goarch: "amd64", bridge: []byte("package bridge\n")}
			if err := writePythonTarget(out, "source", s, built); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(out, "setup.py"))
			if generated {
				if !os.IsNotExist(err) {
					t.Fatalf("generated setup.py remains after source regeneration: err=%v data=%q", err, data)
				}
			} else if err != nil || string(data) != setup {
				t.Fatalf("user-owned setup.py changed: err=%v data=%q", err, data)
			}
		})
	}

	t.Run("generated CRLF", func(t *testing.T) {
		out := t.TempDir()
		setup := "# Code generated by logos bind. DO NOT EDIT.\r\nfrom setuptools import setup\r\n"
		if err := os.WriteFile(filepath.Join(out, "setup.py"), []byte(setup), 0o666); err != nil {
			t.Fatal(err)
		}
		built := &nativeBuildOutput{goos: "linux", goarch: "amd64", bridge: []byte("package bridge\n")}
		if err := writePythonTarget(out, "source", s, built); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(out, "setup.py")); !os.IsNotExist(err) {
			t.Fatalf("generated CRLF setup.py remains after source regeneration: %v", err)
		}
	})

	t.Run("embedded marker", func(t *testing.T) {
		out := t.TempDir()
		setup := "# custom user setup\n# Code generated by logos bind. DO NOT EDIT.\n"
		if err := os.WriteFile(filepath.Join(out, "setup.py"), []byte(setup), 0o666); err != nil {
			t.Fatal(err)
		}
		built := &nativeBuildOutput{goos: "linux", goarch: "amd64", bridge: []byte("package bridge\n")}
		if err := writePythonTarget(out, "source", s, built); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(out, "setup.py"))
		if err != nil || string(data) != setup {
			t.Fatalf("user setup.py mentioning the generator marker changed: err=%v data=%q", err, data)
		}
	})
}

func TestWritePythonSourceRejectsStaleSharedLibrary(t *testing.T) {
	s := pythonTestSchema(t, "package p\nfunc Answer() int32 { return 42 }\n")
	out := t.TempDir()
	libName := "lib" + s.Library + ".so"
	lib := filepath.Join(t.TempDir(), libName)
	if err := os.WriteFile(lib, []byte("native library"), 0o666); err != nil {
		t.Fatal(err)
	}
	built := &nativeBuildOutput{libPath: lib, libName: libName, goos: "linux", goarch: "amd64", bridge: []byte("// Code generated by logos bind. DO NOT EDIT.\npackage main\n")}
	if err := writePythonTarget(out, "shared", s, built); err != nil {
		t.Fatal(err)
	}
	snapshot := map[string]string{}
	if err := filepath.WalkDir(out, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(out, path)
		if err != nil {
			return err
		}
		snapshot[rel] = string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := writePythonTarget(out, "source", s, built); err == nil || !strings.Contains(err.Error(), "stale native library") || !strings.Contains(err.Error(), "clean output directory") {
		t.Fatalf("source regeneration error = %v, want stale library clean output directory diagnostic", err)
	}
	for rel, want := range snapshot {
		data, err := os.ReadFile(filepath.Join(out, rel))
		if err != nil || string(data) != want {
			t.Fatalf("%s changed despite stale library rejection: err=%v", rel, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "bridge", "bridge.go")); !os.IsNotExist(err) {
		t.Fatalf("bridge/bridge.go was written before rejecting stale library: %v", err)
	}
}

func TestPythonCancelTokenIDRejectsForeignAndDuckTokens(t *testing.T) {
	s := pythonTestSchema(t, "package p\n\nimport (\n\t\"context\"\n\t\"iter\"\n)\n\nfunc Wait(ctx context.Context) int32 { return 0 }\nfunc Count(ctx context.Context) iter.Seq[int32] { return nil }\n")
	other := pythonTestSchema(t, "package q\nfunc Answer() int32 { return 42 }\n")
	art := generatePythonBindings(s)
	otherArt := generatePythonBindings(other)
	if n := strings.Count(string(art.InitPy), "_ffi.cancel_token_id(token)"); n < 2 {
		t.Fatalf("generated Python uses cancel_token_id %d times, want wire and stream bodies:\n%s", n, art.InitPy)
	}
	if strings.Contains(string(art.InitPy), "token.raw_id") {
		t.Fatalf("generated Python still accesses token.raw_id directly:\n%s", art.InitPy)
	}
	if !strings.Contains(string(art.FfiPy), "def cancel_token_id") {
		t.Fatalf("generated _ffi.py lacks cancel_token_id helper:\n%s", art.FfiPy)
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	dir := t.TempDir()
	ffiA := filepath.Join(dir, "a_ffi.py")
	ffiB := filepath.Join(dir, "b_ffi.py")
	if err := os.WriteFile(ffiA, art.FfiPy, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ffiB, otherArt.FfiPy, 0o666); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "check_cancel_token.py")
	const pyScript = `import sys

def load(path):
    src = open(path).read()
    stub = "class _Stub:\n    def __getattr__(self, name):\n        return lambda *a, **k: 0\nLIB = _Stub()\n"
    src = src.replace("LIB = _load_library()", stub)
    if "LIB = _Stub()" not in src:
        raise SystemExit("stub replacement failed")
    ns = {"__name__": "ffi_under_test", "__file__": path}
    exec(compile(src, path, "exec"), ns)
    return ns

a = load(sys.argv[1])
b = load(sys.argv[2])
assert a["cancel_token_id"](None) == 0
own = object.__new__(a["CancelToken"])
own._id = 12345
assert a["cancel_token_id"](own) == 12345
foreign = object.__new__(b["CancelToken"])
foreign._id = 999
try:
    a["cancel_token_id"](foreign)
    raise SystemExit("foreign token accepted")
except TypeError:
    pass

class Duck:
    raw_id = 777

try:
    a["cancel_token_id"](Duck())
    raise SystemExit("duck-typed token accepted")
except TypeError:
    pass
print("CANCEL_TOKEN_OK")
`
	if err := os.WriteFile(script, []byte(pyScript), 0o666); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(t.Context(), pyBin, script, ffiA, ffiB).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "CANCEL_TOKEN_OK") {
		t.Fatalf("cancel_token_id check failed: err=%v out=%s", err, out)
	}
}

func TestEndToEndBindPython(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live Python binding test in -short mode")
	}
	testenv.MustHaveGoBuild(t)
	testenv.MustHaveCGO(t)
	switch runtime.GOOS {
	case "linux", "darwin":
	default:
		t.Skipf("skipping live Python test on %s", runtime.GOOS)
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	logos := logosBinary(t)
	modDir := writeSampleLogosModule(t)
	vaultFile := filepath.Join(modDir, "vault.lgo")
	vaultSrc, err := os.ReadFile(vaultFile)
	if err != nil {
		t.Fatal(err)
	}
	vaultSrc = append(vaultSrc, []byte(`
func BlockingPull(ctx context.Context) iter.Seq[int32] {
	<-ctx.Done()
	if ctx.Err() == nil {
		yield 0
	}
}

func Add64(v int64) int64 { return v }

func InvalidString() string { return string([]byte{0xff}) }
`)...)
	if err := os.WriteFile(vaultFile, vaultSrc, 0o666); err != nil {
		t.Fatal(err)
	}

	outDir := filepath.Join(t.TempDir(), "pybind")
	runBindSubprocess(t, modDir, logos, "bind", "-target", "python", "-o", outDir, ".")
	if _, err := os.Stat(filepath.Join(outDir, "setup.py")); err != nil {
		t.Fatalf("shared Python binding output lacks platform-tag setup hook: %v", err)
	}

	const pyScript = `import array
import asyncio
import math
import threading
import time
import logos_vault as v

# 1. Register-direct scalar fast-path & GoError.
assert v.fast_mul(6, 7) == 42
assert v.fast_mul(-12, 5) == -60
try:
    v.add64(2**63)
    raise AssertionError("expected out-of-range integer rejection")
except v.WireError:
    pass
try:
    v.invalid_string()
    raise AssertionError("expected non-UTF-8 Go string rejection")
except v.WireError:
    pass
assert math.isclose(v.safe_div(21.0, 2.0), 10.5, rel_tol=1e-9)

try:
    v.safe_div(1.0, 0.0)
    raise AssertionError("expected GoError")
except v.GoError as exc:
    assert "divide by zero" in str(exc)

# 2. Panic containment -> GoPanicError.
try:
    v.trigger_panic("py311")
    raise AssertionError("expected GoPanicError")
except v.GoPanicError as exc:
    assert "boom:py311" in str(exc)

# 3. Context-managed Handle + explicit close InvalidHandleError.
with v.new_vault(100) as vault:
    assert vault.is_open
    assert vault.add(25) == 125
    assert vault.total() == 125
assert not vault.is_open
try:
    vault.total()
    raise AssertionError("expected InvalidHandleError")
except v.InvalidHandleError:
    pass

# 4. Multi-value tuple unpacking & zero-copy memoryview / bytearray borrows.
left, rlen = v.split_pair("alpha:bravo")
assert left == "alpha" and rlen == 5

buf = bytearray([0x00, 0x0F, 0xF0, 0xFF])
assert v.echo_bytes(memoryview(buf)) == bytes([0xFF, 0xF0, 0x0F, 0x00])
wide = memoryview(array.array("H", [1, 2, 3, 4]))
assert v.echo_bytes(wide) == bytes(x ^ 0xFF for x in wide.tobytes())
strided = memoryview(bytearray(range(8)))[::2]
assert v.echo_bytes(strided) == bytes(x ^ 0xFF for x in strided.tobytes())

# 5. LoGOs closed union -> Python 3.10 structural pattern matching.
d1 = v.evaluate(True, "tok-py")
match d1:
    case v.Approved(token=tok, digest=dig):
        assert tok == "tok-py" and dig == (10, 20, 30, 40)
    case _:
        raise AssertionError(f"unexpected {d1!r}")

d2 = v.evaluate(False, "nope")
match d2:
    case v.Rejected(code=c, reason=r):
        assert c == 403 and r == "denied:nope"
    case _:
        raise AssertionError(f"unexpected {d2!r}")

# 6. Recursive @dataclass(slots=True) Node tree.
leaf = v.Node(label="leaf", score=1.5, tags={}, items=[], note=None, next=None)
root = v.Node(
    label="root",
    score=9.5,
    tags={"env": 7},
    items=["a", "b"],
    note="memo",
    next=leaf,
)
cnt, summary = v.summarize_tree(root)
assert cnt == 2 and summary == "root(memo)->leaf"

# 7. Thread CancelToken + sync Stream.
with v.CancelToken() as tok:
    def _bg_cancel() -> None:
        time.sleep(0.03)
        tok.cancel()

    th = threading.Thread(target=_bg_cancel)
    th.start()
    try:
        v.wait_for_cancel(token=tok)
        raise AssertionError("expected canceled GoError")
    except v.GoError as exc:
        assert "canceled" in str(exc)
    th.join()

assert list(v.range_squares(4)) == [1, 4, 9, 16]

# 8. Native asyncio task.cancel() -> Go context.Context cancellation & async for stream.
async def main() -> None:
    assert await v.fast_mul_async(8, 9) == 72

    task = asyncio.create_task(v.wait_for_cancel_async())
    await asyncio.sleep(0.03)
    task.cancel()
    try:
        await task
        raise AssertionError("expected asyncio.CancelledError")
    except asyncio.CancelledError:
        pass

    seen: list[int] = []
    got_err = False
    try:
        async for item in v.checked_count(5, 3):
            seen.append(item)
    except v.GoError as exc:
        got_err = "stopped at target" in str(exc)
    assert got_err and seen == [10, 20]

    blocker = v.blocking_pull()
    pull = asyncio.create_task(anext(blocker))
    await asyncio.sleep(0.05)
    pull.cancel()
    try:
        await pull
        raise AssertionError("expected stream pull cancellation")
    except asyncio.CancelledError:
        pass
    try:
        await anext(blocker)
        raise AssertionError("canceled stream remained open")
    except StopAsyncIteration:
        pass

asyncio.run(main())
print("PYTHON_BIND_OK")
`

	scriptFile := filepath.Join(t.TempDir(), "driver.py")
	if err := os.WriteFile(scriptFile, []byte(pyScript), 0o666); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), pyBin, scriptFile)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+outDir)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "PYTHON_BIND_OK") {
		t.Fatalf("python3 driver failed: err=%v\n%s", err, out)
	}
}

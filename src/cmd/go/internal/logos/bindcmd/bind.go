// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package bindcmd implements "logos bind".
package bindcmd

import (
	"archive/zip"
	"bytes"
	"context"
	"debug/elf"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/gover"
)

var CmdBind = &base.Command{
	UsageLine: "logos bind [-target android] [-format aar|jni-source] [-abi list] [-javapkg name] [-classpath path] -o output package",
	Short:     "generate Android bindings for a package",
	Long: `
Bind generates Kotlin bindings for the exported functions of one .lgo or
.go package and builds the shared library they call. Methods, types that
no function mentions, constants and variables are not bound.

Parameters and results may be booleans, sized numbers, strings, slices,
maps with basic keys, exported structs with exported fields, and the
option type T?. A function returns at most one value and an optional
error, which Kotlin receives as a GoException. A leading context.Context
makes a suspend function that is canceled with its coroutine. A result
of type iter.Seq[V] or iter.Seq2[V, error] makes a Flow. Every value is
copied across the boundary. Pointers, interfaces, closed unions,
channels and function values are rejected.

The -format flag selects the output. The default, aar, writes an Android
archive to the -o file and needs kotlinc on PATH. The jni-source format
writes jniLibs and kotlin directories under the -o directory for a
Gradle project to compile.

The -abi flag is a comma-separated list of arm64-v8a, x86_64,
armeabi-v7a and x86. The default is arm64-v8a,x86_64. Set
ANDROID_NDK_HOME to the NDK that supplies the C compiler. Libraries have
load segments aligned to 16 KiB.

The -classpath flag is passed to kotlinc. Suspend functions and flows
need kotlinx-coroutines-core on it, and in the app.
	`,
}

var (
	bindO         = CmdBind.Flag.String("o", "", "")
	bindTarget    = CmdBind.Flag.String("target", "android", "")
	bindFormat    = CmdBind.Flag.String("format", "aar", "")
	bindABI       = CmdBind.Flag.String("abi", "arm64-v8a,x86_64", "")
	bindJavaPkg   = CmdBind.Flag.String("javapkg", "", "")
	bindClasspath = CmdBind.Flag.String("classpath", "", "")
)

func Register(root *base.Command) {
	CmdBind.Run = runBind
	root.Commands = append(root.Commands, CmdBind)
}

var abiArch = map[string]string{
	"arm64-v8a":   "arm64",
	"x86_64":      "amd64",
	"armeabi-v7a": "arm",
	"x86":         "386",
}

const pageSize = 16384

type listedPackage struct {
	ImportPath      string
	Name            string
	Dir             string
	Export          string
	Standard        bool
	DepOnly         bool
	CompiledGoFiles []string
	ImportMap       map[string]string
	Module          *struct {
		Path string
		Dir  string
		Main bool
	}
}

type binding struct {
	*bindings
	javaPkg    string
	library    string
	modulePath string
	roots      []string
}

func runBind(ctx context.Context, cmd *base.Command, args []string) {
	if len(args) != 1 || *bindO == "" {
		base.Fatalf("usage: %s", cmd.UsageLine)
	}
	if err := run(ctx, args[0]); err != nil {
		base.Fatalf("logos bind: %v", err)
	}
}

func run(ctx context.Context, pattern string) error {
	abis, err := checkFlags()
	if err != nil {
		return err
	}
	output, err := filepath.Abs(*bindO)
	if err != nil {
		return err
	}
	b, err := load(ctx, pattern, abis)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "logos-bind-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	libraries, err := b.build(ctx, work, abis)
	if err != nil {
		return err
	}
	if *bindFormat == "jni-source" {
		return b.writeSources(output, libraries)
	}
	return b.writeAAR(ctx, output, work, libraries)
}

func checkFlags() ([]string, error) {
	if *bindTarget != "android" {
		return nil, fmt.Errorf("unsupported target %q; only android is available", *bindTarget)
	}
	if *bindFormat != "aar" && *bindFormat != "jni-source" {
		return nil, fmt.Errorf("unknown format %q", *bindFormat)
	}
	abis := strings.Split(*bindABI, ",")
	for _, abi := range abis {
		if abiArch[abi] == "" {
			return nil, fmt.Errorf("unknown ABI %q", abi)
		}
	}
	return abis, nil
}

// load generates the bindings once per requested ABI and requires the
// results to agree, because one Kotlin schema serves every slice.
func load(ctx context.Context, pattern string, abis []string) (*binding, error) {
	var first *binding
	for _, abi := range abis {
		b, err := loadABI(ctx, pattern, abiArch[abi])
		if err != nil {
			return nil, err
		}
		if first == nil {
			first = b
		}
		if !bytes.Equal(first.bridge, b.bridge) || !bytes.Equal(first.kotlin, b.kotlin) {
			return nil, fmt.Errorf("the exports of %s differ between ABIs %s and %s", pattern, abis[0], abi)
		}
	}
	return first, nil
}

func loadABI(ctx context.Context, pattern, goarch string) (*binding, error) {
	pkgs, err := listPackages(ctx, pattern, goarch)
	if err != nil {
		return nil, err
	}
	pkg, typed, err := check(pkgs)
	if err != nil {
		return nil, err
	}
	b := &binding{
		javaPkg:    *bindJavaPkg,
		library:    "logos" + strings.ToLower(pkg.Name),
		modulePath: pkg.Module.Path,
	}
	if b.javaPkg == "" {
		b.javaPkg = "go." + strings.ToLower(pkg.Name)
	}
	for _, p := range pkgs {
		if p.Module != nil && p.Module.Main && !slices.Contains(b.roots, p.Module.Dir) {
			b.roots = append(b.roots, p.Module.Dir)
		}
	}
	b.bindings, err = generate(typed, b.javaPkg, b.library)
	return b, err
}

func (b *binding) kotlinFile() string {
	return filepath.Join("kotlin", filepath.FromSlash(strings.ReplaceAll(b.javaPkg, ".", "/")), "Bindings.kt")
}

// build writes the bridge as a module of its own, so that its use of cgo
// does not change the cgo policy of the bound module, and links one
// shared library per ABI. The bridge module path lies under the bound
// module path, which admits imports of internal packages.
func (b *binding) build(ctx context.Context, work string, abis []string) (map[string]string, error) {
	bridge := filepath.Join(work, "bridge")
	workFile := filepath.Join(work, "go.work")
	var uses strings.Builder
	fmt.Fprintf(&uses, "go %s\n\nuse %q\n", gover.Local(), bridge)
	for _, root := range b.roots {
		fmt.Fprintf(&uses, "use %q\n", root)
	}
	err := errors.Join(
		writeFile(workFile, []byte(uses.String())),
		writeFile(filepath.Join(bridge, "go.mod"), fmt.Appendf(nil, "module %s/logosbindbridge\n\ngo %s\n", b.modulePath, gover.Local())),
		writeFile(filepath.Join(bridge, "bridge.go"), b.bridge),
		writeFile(filepath.Join(bridge, "jni.c"), b.shim),
	)
	if err != nil {
		return nil, err
	}

	libraries := map[string]string{}
	ldflags := fmt.Sprintf("-ldflags=-extldflags=-Wl,-z,max-page-size=%d", pageSize)
	for _, abi := range abis {
		out := filepath.Join(work, "jni", abi, "lib"+b.library+".so")
		cmd, err := toolchain(ctx, abiArch[abi], "build", "-buildmode=c-shared", "-trimpath", "-buildvcs=false", ldflags, "-o", out, ".")
		if err != nil {
			return nil, err
		}
		cmd.Dir = bridge
		cmd.Env = append(cmd.Env, "GOWORK="+workFile, "GOFLAGS=")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("building %s: %w", abi, err)
		}
		if err := checkAlignment(out); err != nil {
			return nil, err
		}
		libraries[abi] = out
	}
	return libraries, nil
}

func (b *binding) writeSources(output string, libraries map[string]string) error {
	for abi, library := range libraries {
		data, err := os.ReadFile(library)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(output, "jniLibs", abi, filepath.Base(library)), data); err != nil {
			return err
		}
	}
	return writeFile(filepath.Join(output, b.kotlinFile()), b.kotlin)
}

func (b *binding) writeAAR(ctx context.Context, output, work string, libraries map[string]string) error {
	source := filepath.Join(work, b.kotlinFile())
	jar := filepath.Join(work, "classes.jar")
	manifest := filepath.Join(work, "AndroidManifest.xml")
	err := errors.Join(
		writeFile(source, b.kotlin),
		writeFile(manifest, fmt.Appendf(nil, "<manifest xmlns:android=\"http://schemas.android.com/apk/res/android\" package=%q>\n\t<uses-sdk android:minSdkVersion=\"21\"/>\n</manifest>\n", b.javaPkg)),
	)
	if err != nil {
		return err
	}
	args := []string{source, "-d", jar}
	if *bindClasspath != "" {
		args = append(args, "-classpath", *bindClasspath)
	}
	compile := exec.CommandContext(ctx, "kotlinc", args...)
	compile.Stdout, compile.Stderr = os.Stderr, os.Stderr
	if err := compile.Run(); err != nil {
		return fmt.Errorf("-format=aar compiles with kotlinc: %w", err)
	}
	entries := map[string]string{"classes.jar": jar, "AndroidManifest.xml": manifest}
	for abi, library := range libraries {
		entries["jni/"+abi+"/"+filepath.Base(library)] = library
	}
	return writeArchive(output, entries)
}

func toolchain(ctx context.Context, goarch string, args ...string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Args[0] = "logos"
	cmd.Env = append(cfg.SelfEnv(os.Environ()), "GOOS=android", "GOARCH="+goarch, "CGO_ENABLED=1", "GOARM=7")
	return cmd, nil
}

func listPackages(ctx context.Context, pattern, goarch string) ([]*listedPackage, error) {
	cmd, err := toolchain(ctx, goarch, "list", "-deps", "-export", "-compiled",
		"-json=ImportPath,Name,Dir,Export,Standard,DepOnly,CompiledGoFiles,ImportMap,Module", pattern)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("loading %s for android/%s: %w", pattern, goarch, err)
	}
	var pkgs []*listedPackage
	for dec := json.NewDecoder(&stdout); ; {
		p := new(listedPackage)
		if err := dec.Decode(p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
}

// check type-checks the one named package from its compiled files, which
// for a .lgo package are its lowered Go files.
func check(pkgs []*listedPackage) (*listedPackage, *types.Package, error) {
	exports := map[string]string{}
	var named []*listedPackage
	for _, p := range pkgs {
		exports[p.ImportPath] = p.Export
		if !p.DepOnly {
			named = append(named, p)
		}
	}
	if len(named) != 1 {
		return nil, nil, fmt.Errorf("expected one package, found %d", len(named))
	}
	pkg := named[0]
	if pkg.Name == "main" || pkg.Module == nil || !pkg.Module.Main {
		return nil, nil, fmt.Errorf("%s cannot be bound: it must be a library package of a main module", pkg.ImportPath)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range pkg.CompiledGoFiles {
		if !filepath.IsAbs(name) {
			name = filepath.Join(pkg.Dir, name)
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, err
		}
		files = append(files, f)
	}
	gc := importer.ForCompiler(fset, "gc", func(importPath string) (io.ReadCloser, error) {
		file := exports[importPath]
		if file == "" {
			return nil, fmt.Errorf("no export data for %s", importPath)
		}
		return os.Open(file)
	})
	conf := types.Config{Importer: mappedImporter{gc, pkg.ImportMap}}
	typed, err := conf.Check(pkg.ImportPath, fset, files, nil)
	return pkg, typed, err
}

type mappedImporter struct {
	types.Importer
	paths map[string]string
}

func (m mappedImporter) Import(importPath string) (*types.Package, error) {
	if mapped := m.paths[importPath]; mapped != "" {
		importPath = mapped
	}
	return m.Importer.Import(importPath)
}

func checkAlignment(name string) error {
	f, err := elf.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	for _, p := range f.Progs {
		if p.Type == elf.PT_LOAD && p.Align < pageSize {
			return fmt.Errorf("%s: load segment alignment %#x is below %#x", filepath.Base(name), p.Align, pageSize)
		}
	}
	return nil
}

func writeFile(name string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o777); err != nil {
		return err
	}
	return os.WriteFile(name, data, 0o666)
}

func writeArchive(output string, entries map[string]string) error {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		data, err := os.ReadFile(entries[name])
		if err != nil {
			return err
		}
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	if err := z.Close(); err != nil {
		return err
	}
	return writeFile(output, buf.Bytes())
}

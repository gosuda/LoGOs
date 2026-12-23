// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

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
	"cmd/go/internal/fsys"
	"cmd/go/internal/gover"
	"cmd/internal/quoted"

	"golang.org/x/mod/modfile"
)

var CmdBind = &base.Command{
	UsageLine: "logos bind [-target android|c|cpp|rust|python|nodejs] [-format aar|jni-source|shared|static|addon|source] [-prefix name] [-abi list] [-javapkg name] [-classpath path] [-python-platform tag] -o output package",
	Short:     "generate native or Android bindings for a package",
	Long: `
Bind generates foreign-language bindings for the exported declarations of
one .lgo or .go library package and builds the library they call.

Targets:

	-target android (default)
		Generates Kotlin bindings and 16 KiB-aligned Android shared
		libraries. Supports -format aar (default, requires kotlinc)
		and -format jni-source.
	-target c
		Generates C11 header, client wrapper, and pkg-config metadata
		over a two-tier ABI (register-direct scalar/handle calls and
		zero-copy/stack-scratch binary wire calls). Supports -format
		shared (default), -format static, and -format source.
	-target cpp (or c++)
		Generates a header-only C++20 wrapper (include/<prefix>.hpp),
		companion C11 header, and pkg-config metadata with Result<T>,
		typed exceptions, zero-copy string_view/span inputs, RAII
		handles, CancelToken, and range-for Stream<T>. Supports -format
		shared (default), -format static, and -format source.
	-target rust
		Generates a zero-dependency Rust 2021 Cargo crate (Cargo.toml,
		build.rs, src/lib.rs) with safe Result<T, LogosError> wrappers,
		Rust enum closed unions, Send + Sync + Drop handles,
		CancelToken, and Iterator + Drop streams. Supports -format
		shared (default), -format static, and -format source.
	-target python
		Generates a typed zero-dependency Python 3.10+ package
		(pyproject.toml, <pkg>/__init__.py, <pkg>/_ffi.py, py.typed)
		with pre-bound ctypes register-direct scalar calls, thread-local
		1 KiB scratch buffers, @dataclass(slots=True) types, context
		managers, asyncio cancellation, and sync/async Stream[T].
		Supports -format shared (default) and -format source.
	-target nodejs (or node)
		Generates a zero-dependency Node-API package (package.json,
		index.js, index.mjs, index.d.ts, and compiled <lib>.node addon)
		with register-direct N-API C scalar callbacks, libuv
		napi_async_work Promise methods, AbortSignal cancellation,
		FinalizationRegistry + Symbol.dispose handles, and sync/async
		Stream<T> iterators. Supports -format shared (or addon, default)
		and -format source.

Native targets support booleans, sized integers, int/uint, floats, strings,
byte slices, slices, fixed-size arrays, maps with basic keys, exported value
structs (including recursive structs), options (T? and *T?), LoGOs closed
unions, multi-value results, stateful *Handle receivers with methods,
leading context.Context cancellation tokens, and iter.Seq / iter.Seq2 pull
streams.
	`,
}

var (
	bindO              = CmdBind.Flag.String("o", "", "")
	bindTarget         = CmdBind.Flag.String("target", "android", "")
	bindFormat         = CmdBind.Flag.String("format", "", "")
	bindPrefix         = CmdBind.Flag.String("prefix", "", "")
	bindABI            = CmdBind.Flag.String("abi", "arm64-v8a,x86_64", "")
	bindJavaPkg        = CmdBind.Flag.String("javapkg", "", "")
	bindClasspath      = CmdBind.Flag.String("classpath", "", "")
	bindPythonPlatform = CmdBind.Flag.String("python-platform", "", "")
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
	defer cleanupNormalizedOverlays()
	if err := initBindOverlay(); err != nil {
		return fmt.Errorf("loading source overlay: %w", err)
	}
	target := canonicalTarget(*bindTarget)
	output, err := filepath.Abs(*bindO)
	if err != nil {
		return err
	}
	if isNativeTarget(target) {
		format, err := checkNativeFlags(target, *bindFormat)
		if err != nil {
			return err
		}
		return runNative(ctx, target, format, pattern, output)
	}

	abis, format, err := checkAndroidFlags(target, *bindFormat)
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
	defer func() {
		_ = os.RemoveAll(work)
	}()

	libraries, err := b.build(ctx, work, abis)
	if err != nil {
		return err
	}
	if format == "jni-source" {
		return b.writeSources(output, libraries)
	}
	return b.writeAAR(ctx, output, work, libraries)
}

func checkAndroidFlags(target, format string) ([]string, string, error) {
	if target != "android" {
		return nil, "", fmt.Errorf("unsupported target %q", target)
	}
	if format == "" {
		format = "aar"
	}
	if format != "aar" && format != "jni-source" {
		return nil, "", fmt.Errorf("unknown format %q", format)
	}
	abis := strings.Split(*bindABI, ",")
	for _, abi := range abis {
		if abiArch[abi] == "" {
			return nil, "", fmt.Errorf("unknown ABI %q", abi)
		}
	}
	return abis, format, nil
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
	pkg, typed, err := check(pkgs, goarch)
	if err != nil {
		return nil, err
	}
	b := &binding{
		javaPkg:    *bindJavaPkg,
		library:    "logos" + strings.ToLower(pkg.Name),
		modulePath: pkg.ImportPath,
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
	workData, err := workFileData(bridge, b.roots)
	if err != nil {
		return nil, err
	}
	err = errors.Join(
		writeFile(workFile, workData),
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
		cmd.Env = append(cmd.Env, "GOWORK="+workFile)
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
	b.removeStaleLibraries(output, libraries)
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

func (b *binding) removeStaleLibraries(output string, libraries map[string]string) {
	root := filepath.Join(output, "jniLibs")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	name := "lib" + b.library + ".so"
	for _, entry := range entries {
		if !entry.IsDir() || libraries[entry.Name()] != "" {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		_ = os.Remove(filepath.Join(dir, name))
		if rest, err := os.ReadDir(dir); err == nil && len(rest) == 0 {
			_ = os.Remove(dir)
		}
	}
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
	return toolchainForTarget(ctx, "android", goarch, args...)
}

func toolchainForTarget(ctx context.Context, goos, goarch string, args ...string) (*exec.Cmd, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Args[0] = "logos"
	env := cfg.SelfEnv(os.Environ())
	drops := append([]string{"GOFLAGS"}, unchangedCompilerEnv()...)
	env = withoutEnv(env, drops...)
	goflags, err := sourceSelectionGOFLAGSNormalized()
	if err != nil {
		return nil, fmt.Errorf("normalizing source overlay: %w", err)
	}
	env = append(env, "GOFLAGS="+goflags, "GOOS="+goos, "GOARCH="+goarch, "CGO_ENABLED=1")
	if goos == "android" {
		env = append(env, "GOARM=7")
	}
	cmd.Env = env
	return cmd, nil
}

type bindOverlayJSON struct {
	Replace map[string]string
}

var normalizedOverlayFiles = map[string]string{}

func bindOverlayPath(flags []string) (string, bool) {
	var path string
	present := false
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f == "-overlay" || f == "--overlay" {
			present = true
			path = ""
			if i+1 < len(flags) {
				path = flags[i+1]
				i++
			}
			continue
		}
		for _, pfx := range []string{"-overlay=", "--overlay="} {
			if rest, ok := strings.CutPrefix(f, pfx); ok {
				present = true
				path = rest
			}
		}
	}
	return path, present
}

func initBindOverlay() error {
	path, present := bindOverlayPath(base.GOFLAGS())
	if !present || path == "" {
		return nil
	}
	normalized, err := normalizeBindOverlay(path)
	if err != nil {
		return err
	}
	fsys.OverlayFile = normalized
	return fsys.Init()
}

func normalizeBindOverlay(path string) (string, error) {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if cached := normalizedOverlayFiles[absPath]; cached != "" {
		return cached, nil
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", err
	}
	var rawOverlay struct {
		Replace json.RawMessage
	}
	if err := json.Unmarshal(data, &rawOverlay); err != nil {
		return "", err
	}
	type replacement struct {
		from string
		to   string
	}
	var replacements []replacement
	if len(rawOverlay.Replace) != 0 && string(rawOverlay.Replace) != "null" {
		dec := json.NewDecoder(bytes.NewReader(rawOverlay.Replace))
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '{' {
			return "", fmt.Errorf("overlay Replace is not a JSON object")
		}
		for dec.More() {
			tok, err := dec.Token()
			if err != nil {
				return "", err
			}
			from, ok := tok.(string)
			if !ok {
				return "", fmt.Errorf("overlay Replace key is not a string")
			}
			var to string
			if err := dec.Decode(&to); err != nil {
				return "", err
			}
			replacements = append(replacements, replacement{from: from, to: to})
		}
		tok, err = dec.Token()
		if err != nil {
			return "", err
		}
		if delim, ok := tok.(json.Delim); !ok || delim != '}' {
			return "", fmt.Errorf("overlay Replace object is malformed")
		}
	}
	normalized := bindOverlayJSON{Replace: make(map[string]string, len(replacements))}
	seen := make(map[string]string, len(replacements))
	for _, repl := range replacements {
		from := repl.from
		if from == "" {
			return "", fmt.Errorf("empty string key in overlay map")
		}
		originalFrom := from
		if !filepath.IsAbs(from) {
			from, err = filepath.Abs(from)
			if err != nil {
				return "", err
			}
		}
		from = filepath.Clean(from)
		if old, ok := seen[from]; ok {
			return "", fmt.Errorf("duplicate paths %s and %s in overlay map", old, originalFrom)
		}
		seen[from] = originalFrom
		to := repl.to
		if to != "" && !filepath.IsAbs(to) {
			to, err = filepath.Abs(to)
			if err != nil {
				return "", err
			}
		}
		normalized.Replace[from] = to
	}
	data, err = json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "logos-bind-overlay-*.json")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", err
	}
	normalizedOverlayFiles[absPath] = name
	return name, nil
}

func normalizeOverlayFlags(flags []string) ([]string, error) {
	path, present := bindOverlayPath(flags)
	if !present || path == "" {
		return slices.Clone(flags), nil
	}
	normalized, err := normalizeBindOverlay(path)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(flags))
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f == "-overlay" || f == "--overlay" {
			if i+1 < len(flags) {
				i++
			}
			continue
		}
		overlay := false
		for _, pfx := range []string{"-overlay=", "--overlay="} {
			if _, ok := strings.CutPrefix(f, pfx); ok {
				overlay = true
			}
		}
		if !overlay {
			out = append(out, f)
		}
	}
	return append(out, "-overlay="+normalized), nil
}

func cleanupNormalizedOverlays() {
	for original, normalized := range normalizedOverlayFiles {
		_ = os.Remove(normalized)
		delete(normalizedOverlayFiles, original)
	}
}

func sourceSelectionGOFLAGSNormalized() (string, error) {
	flags, err := normalizeOverlayFlags(base.GOFLAGS())
	if err != nil {
		return "", err
	}
	return sourceSelectionFromGOFLAGS(flags), nil
}

func withoutEnv(env []string, names ...string) []string {
	drop := map[string]bool{}
	for _, name := range names {
		drop[name] = true
	}
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, ok := strings.Cut(kv, "=")
		return ok && drop[name]
	})
}

func unchangedCompilerEnv() []string {
	var names []string
	for _, v := range cfg.CmdEnv {
		if (v.Name == "CC" || v.Name == "CXX") && !v.Changed {
			names = append(names, v.Name)
		}
	}
	return names
}

func sourceSelectionFromGOFLAGS(flags []string) string {
	var keep []string
	for i := 0; i < len(flags); i++ {
		f := flags[i]
		if f == "-tags" || f == "--tags" {
			if i+1 < len(flags) {
				keep = append(keep, f, flags[i+1])
				i++
			}
			continue
		}
		if strings.HasPrefix(f, "-tags=") || strings.HasPrefix(f, "--tags=") {
			keep = append(keep, f)
			continue
		}
		if f == "-overlay" || f == "--overlay" {
			if i+1 < len(flags) {
				ov := flags[i+1]
				if abs, err := filepath.Abs(ov); err == nil {
					ov = abs
				}
				keep = append(keep, f, ov)
				i++
			}
			continue
		}
		for _, pfx := range []string{"-overlay=", "--overlay="} {
			if rest, ok := strings.CutPrefix(f, pfx); ok {
				if abs, err := filepath.Abs(rest); err == nil {
					rest = abs
				}
				keep = append(keep, pfx+rest)
			}
		}
	}
	if len(keep) == 0 {
		return ""
	}
	joined, err := quoted.Join(keep)
	if err != nil {
		return ""
	}
	return joined
}

func listPackages(ctx context.Context, pattern, goarch string) ([]*listedPackage, error) {
	return listPackagesForTarget(ctx, "android", goarch, pattern)
}

func discoverGoWork() string {
	if work := os.Getenv("GOWORK"); work != "" && work != "auto" {
		if work == "off" {
			return ""
		}
		abs, err := filepath.Abs(work)
		if err == nil {
			return abs
		}
		return ""
	}
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for {
		path := filepath.Join(dir, "go.work")
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func workFileData(bridge string, roots []string) ([]byte, error) {
	original := discoverGoWork()
	if original == "" {
		var uses strings.Builder
		fmt.Fprintf(&uses, "go %s\n\nuse %q\n", gover.Local(), bridge)
		for _, root := range roots {
			fmt.Fprintf(&uses, "use %q\n", root)
		}
		return []byte(uses.String()), nil
	}
	data, err := os.ReadFile(original)
	if err != nil {
		return nil, err
	}
	wf, err := modfile.ParseWork(original, data, nil)
	if err != nil {
		return nil, err
	}
	if wf.Go == nil || gover.Compare(wf.Go.Version, gover.Local()) < 0 {
		origVer := ""
		if wf.Go != nil {
			origVer = wf.Go.Version
		}
		if err := wf.AddGoStmt(gover.Local()); err != nil {
			return nil, err
		}
		if origVer != "" && !hasGoDebugDefault(wf) {
			_ = wf.AddGodebug("default", "go"+gover.Lang(origVer))
		}
	}
	baseDir := filepath.Dir(original)
	seen := map[string]bool{}
	var uses []*modfile.Use
	addUse := func(path string) {
		if !filepath.IsAbs(path) {
			path = filepath.Join(baseDir, path)
		}
		path = filepath.Clean(path)
		if !seen[path] {
			seen[path] = true
			uses = append(uses, &modfile.Use{Path: path})
		}
	}
	addUse(bridge)
	for _, root := range roots {
		addUse(root)
	}
	for _, use := range wf.Use {
		addUse(use.Path)
	}
	type replacement struct{ oldPath, oldVersion, newPath, newVersion string }
	var replacements []replacement
	for _, r := range wf.Replace {
		newPath := r.New.Path
		if r.New.Version == "" && newPath != "" && !filepath.IsAbs(newPath) {
			newPath = filepath.Clean(filepath.Join(baseDir, newPath))
		}
		replacements = append(replacements, replacement{r.Old.Path, r.Old.Version, newPath, r.New.Version})
	}
	wf.SetUse(uses)
	for _, r := range replacements {
		if err := wf.DropReplace(r.oldPath, r.oldVersion); err != nil {
			return nil, err
		}
	}
	for _, r := range replacements {
		if err := wf.AddReplace(r.oldPath, r.oldVersion, r.newPath, r.newVersion); err != nil {
			return nil, err
		}
	}
	return modfile.Format(wf.Syntax), nil
}

func hasGoDebugDefault(wf *modfile.WorkFile) bool {
	for _, gd := range wf.Godebug {
		if gd.Key == "default" {
			return true
		}
	}
	return false
}

// check type-checks the one named package from its compiled files, which
// for a .lgo package are its lowered Go files.
func check(pkgs []*listedPackage, goarch string) (*listedPackage, *types.Package, error) {
	pkg, typed, _, err := checkAndImporter(pkgs, goarch)
	return pkg, typed, err
}

func checkAndImporter(pkgs []*listedPackage, goarch string) (*listedPackage, *types.Package, types.Importer, error) {
	exports := map[string]string{}
	var named []*listedPackage
	for _, p := range pkgs {
		exports[p.ImportPath] = p.Export
		if !p.DepOnly {
			named = append(named, p)
		}
	}
	if len(named) != 1 {
		return nil, nil, nil, fmt.Errorf("expected one package, found %d", len(named))
	}
	pkg := named[0]
	if pkg.Name == "main" || pkg.Module == nil || !pkg.Module.Main {
		return nil, nil, nil, fmt.Errorf("%s cannot be bound: it must be a library package of a main module", pkg.ImportPath)
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range pkg.CompiledGoFiles {
		if !filepath.IsAbs(name) {
			name = filepath.Join(pkg.Dir, name)
		}
		data, err := fsys.ReadFile(name)
		if err != nil {
			return nil, nil, nil, err
		}
		f, err := parser.ParseFile(fset, name, data, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, nil, err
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
	sizes := types.SizesFor("gc", goarch)
	if sizes == nil {
		return nil, nil, nil, fmt.Errorf("unknown target architecture %s", goarch)
	}
	imp := mappedImporter{gc, pkg.ImportMap}
	conf := types.Config{Importer: imp, Sizes: sizes}
	typed, err := conf.Check(pkg.ImportPath, fset, files, nil)
	return pkg, typed, imp, err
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
	defer func() {
		_ = f.Close()
	}()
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

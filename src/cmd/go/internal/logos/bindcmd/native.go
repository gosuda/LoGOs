// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"context"
	"debug/macho"
	"encoding/json"
	"errors"
	"fmt"
	"go/types"
	"io"
	"os"
	"path/filepath"
	"strings"

	"cmd/go/internal/cfg"
	"cmd/go/internal/gover"
)

type nativeBuildOutput struct {
	libPath        string
	libName        string
	goos           string
	goarch         string
	pythonPlatform string
	bridge         []byte
}

const stagedCompanionName = "logos_bind_companion.c"

func isNativeTarget(target string) bool {
	switch target {
	case "c", "cpp", "rust", "python", "nodejs":
		return true
	}
	return false
}

func canonicalTarget(target string) string {
	switch target {
	case "c++":
		return "cpp"
	case "node":
		return "nodejs"
	}
	return target
}

func checkNativeFlags(target, format string) (string, error) {
	if format == "" {
		format = "shared"
	}
	switch target {
	case "c", "cpp", "rust":
		if format != "shared" && format != "static" && format != "source" {
			return "", fmt.Errorf("unsupported format %q for target %s (want shared, static, or source)", format, target)
		}
	case "python":
		if format != "shared" && format != "source" {
			return "", fmt.Errorf("unsupported format %q for target %s (want shared or source)", format, target)
		}
	case "nodejs":
		if format == "addon" {
			format = "shared"
		}
		if format != "shared" && format != "source" {
			return "", fmt.Errorf("unsupported format %q for target %s (want shared, addon, or source)", format, target)
		}
		if format == "shared" && cfg.Goos == "windows" {
			return "", fmt.Errorf("single-step .node compilation is not supported on windows; use -format source")
		}
	default:
		return "", fmt.Errorf("unsupported target %q", target)
	}
	return format, nil
}

func runNative(ctx context.Context, target, format, pattern, output string) error {
	goos, goarch := cfg.Goos, cfg.Goarch
	schema, roots, err := loadNativeSchema(ctx, goos, goarch, pattern, *bindPrefix)
	if err != nil {
		return err
	}
	if target == "cpp" {
		if err := validateCppSchema(schema); err != nil {
			return err
		}
	}
	bridgeSrc, err := generateNativeBridge(schema)
	if err != nil {
		return err
	}

	built := &nativeBuildOutput{
		goos:           goos,
		goarch:         goarch,
		pythonPlatform: *bindPythonPlatform,
		bridge:         bridgeSrc,
	}

	work, err := os.MkdirTemp("", "logos-bind-native-")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(work)
	}()

	var nodeArt *nodejsArtifacts
	if target == "nodejs" {
		nodeArt = generateNodeJSBindings(schema)
	}
	if format != "source" {
		library := schema.Library
		var extraFiles map[string][]byte
		var extraArgs []string
		switch target {
		case "cpp":
			cArt := generateCBindings(schema)
			library = schema.cppLibrary()
			extraFiles = map[string][]byte{
				cArt.HeaderName:     cArt.Header,
				stagedCompanionName: cArt.Source,
			}
		case "nodejs":
			extraFiles = map[string][]byte{"napi_shim.c": nodeArt.NapiShimC}
			extraArgs = []string{"nodejs-addon"}
			if goos == "darwin" {
				extraArgs = append(extraArgs, "-ldflags=-extldflags=-Wl,-undefined,dynamic_lookup")
			}
		case "rust":
			library = schema.rustLibrary()
		}
		libPath, err := buildNativeBridge(ctx, work, goos, goarch, format, schema.ImportPath, library, roots, bridgeSrc, extraFiles, extraArgs)
		if err != nil {
			return err
		}
		built.libPath = libPath
		built.libName = filepath.Base(libPath)
	}

	switch target {
	case "c":
		return writeCTarget(output, format, schema, built)
	case "cpp":
		return writeCppTarget(output, format, schema, built)
	case "rust":
		return writeRustTarget(output, format, schema, built)
	case "python":
		return writePythonTarget(output, format, schema, built)
	case "nodejs":
		return writeNodeJSTarget(output, format, nodeArt, built)
	default:
		return fmt.Errorf("unsupported target %q", target)
	}
}

func loadNativeSchema(ctx context.Context, goos, goarch, pattern, prefix string) (*nativeSchema, []string, error) {
	pkgs, err := listPackagesForTarget(ctx, goos, goarch, pattern)
	if err != nil {
		return nil, nil, err
	}
	pkg, typed, imp, err := checkWithImporter(pkgs, goos, goarch)
	if err != nil {
		return nil, nil, err
	}
	factsByPath := make(map[string]*logosPkgFacts, len(pkgs))
	var roots []string
	for _, p := range pkgs {
		if p.Module != nil && p.Module.Main && !containsString(roots, p.Module.Dir) {
			roots = append(roots, p.Module.Dir)
		}
		if p.Export != "" {
			f, err := readLogosFacts(p.Export)
			if err != nil {
				return nil, nil, fmt.Errorf("reading facts for %s: %w", p.ImportPath, err)
			}
			factsByPath[p.ImportPath] = f
		}
	}
	schema, err := extractNativeSchema(typed, imp, factsByPath, prefix)
	if err != nil {
		return nil, nil, err
	}
	_ = pkg
	return schema, roots, nil
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func listPackagesForTarget(ctx context.Context, goos, goarch, pattern string) ([]*listedPackage, error) {
	cmd, err := toolchainForTarget(ctx, goos, goarch, "list", "-deps", "-export", "-compiled",
		"-json=ImportPath,Name,Dir,Export,Standard,DepOnly,CompiledGoFiles,ImportMap,Module", pattern)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("loading %s for %s/%s: %w", pattern, goos, goarch, err)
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

func nativeLibraryFilename(goos, format, library, customFilename string) string {
	if customFilename != "" {
		return customFilename
	}
	if format == "static" {
		return "lib" + library + ".a"
	}
	switch goos {
	case "windows":
		return library + ".dll"
	case "darwin", "ios":
		return "lib" + library + ".dylib"
	default:
		return "lib" + library + ".so"
	}
}

func buildNativeBridge(
	ctx context.Context,
	work, goos, goarch, format, modulePath, library string,
	roots []string,
	bridgeGo []byte,
	extraFiles map[string][]byte,
	extraBuildArgs []string,
) (string, error) {
	bridgeDir := filepath.Join(work, "bridge")
	workFile := filepath.Join(work, "go.work")
	workData, err := workFileData(bridgeDir, roots)
	if err != nil {
		return "", err
	}
	err = errors.Join(
		writeFile(workFile, workData),
		writeFile(filepath.Join(bridgeDir, "go.mod"), fmt.Appendf(nil, "module %s/logosbindbridge\n\ngo %s\n", modulePath, gover.Local())),
		writeFile(filepath.Join(bridgeDir, "bridge.go"), bridgeGo),
	)
	if err != nil {
		return "", err
	}
	for name, content := range extraFiles {
		if err := writeFile(filepath.Join(bridgeDir, name), content); err != nil {
			return "", err
		}
	}

	buildMode := "c-shared"
	if format == "static" {
		buildMode = "c-archive"
	}
	outName := nativeLibraryFilename(goos, format, library, "")
	if len(extraBuildArgs) > 0 && extraBuildArgs[0] == "nodejs-addon" {
		outName = library + ".node"
		extraBuildArgs = extraBuildArgs[1:]
	}
	if goos == "windows" && format == "shared" && len(extraFiles) > 0 {
		extraBuildArgs = append([]string{"-ldflags=-extldflags=-Wl,--export-all-symbols"}, extraBuildArgs...)
	}
	outPath := filepath.Join(work, "out", outName)
	args := []string{"build", "-buildmode=" + buildMode, "-trimpath", "-buildvcs=false"}
	args = append(args, extraBuildArgs...)
	args = append(args, "-o", outPath, ".")

	cmd, err := toolchainForTarget(ctx, goos, goarch, args...)
	if err != nil {
		return "", err
	}
	cmd.Dir = bridgeDir
	cmd.Env = append(cmd.Env, "GOWORK="+workFile)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("building %s (%s/%s): %w", buildMode, goos, goarch, err)
	}
	return outPath, nil
}

func writeCTarget(output, format string, schema *nativeSchema, built *nativeBuildOutput) error {
	art := generateCBindings(schema)
	err := errors.Join(
		writeFile(filepath.Join(output, "include", art.HeaderName), art.Header),
		writeFile(filepath.Join(output, "src", art.SourceName), art.Source),
		writeFile(filepath.Join(output, "pkgconfig", art.PkgCfgName), art.PkgConfig),
	)
	if err != nil {
		return err
	}
	if format == "source" {
		return writeFile(filepath.Join(output, "bridge", "bridge.go"), built.bridge)
	}
	libData, err := os.ReadFile(built.libPath)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(output, "lib", built.libName), libData)
}

func checkWithImporter(pkgs []*listedPackage, goos, goarch string) (*listedPackage, *types.Package, types.Importer, error) {
	_ = goos
	return checkAndImporter(pkgs, goarch)
}

func writeCppTarget(output, format string, schema *nativeSchema, built *nativeBuildOutput) error {
	if err := validateCppSchema(schema); err != nil {
		return err
	}
	art := generateCppBindingsForTarget(schema, built.goos)
	err := errors.Join(
		writeFile(filepath.Join(output, "include", art.HeaderName), art.Header),
		writeFile(filepath.Join(output, "include", art.CHeaderName), art.CHeader),
		writeFile(filepath.Join(output, "pkgconfig", art.PkgCfgName), art.PkgConfig),
	)
	if format == "source" {
		err = errors.Join(err, writeFile(filepath.Join(output, "src", art.CSourceName), art.CSource))
	}
	if err != nil {
		return err
	}
	if format == "source" {
		return writeFile(filepath.Join(output, "bridge", "bridge.go"), built.bridge)
	}
	libData, err := os.ReadFile(built.libPath)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(output, "lib", built.libName), libData)
}

func writeRustTarget(output, format string, schema *nativeSchema, built *nativeBuildOutput) error {
	art := generateRustBindings(schema, format)
	if format == "source" {
		rustLib := schema.rustLibrary()
		for _, name := range []string{
			"lib" + rustLib + ".a",
			"lib" + rustLib + ".so",
			"lib" + rustLib + ".dylib",
			rustLib + ".dll",
		} {
			path := filepath.Join(output, "lib", name)
			if _, err := os.Stat(path); err == nil {
				return fmt.Errorf("source regeneration found stale native library %s; remove it or use a clean output directory", path)
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}
	writes := []generatedWrite{
		{path: filepath.Join(output, "Cargo.toml"), data: art.CargoToml},
		{path: filepath.Join(output, "build.rs"), data: art.BuildRs},
		{path: filepath.Join(output, "src", "lib.rs"), data: art.LibRs},
	}
	if format == "source" {
		writes = append(writes, generatedWrite{path: filepath.Join(output, "bridge", "bridge.go"), data: built.bridge})
	}
	if err := preflightGeneratedWrites(writes); err != nil {
		return err
	}
	var errs []error
	for _, w := range writes {
		errs = append(errs, writeFile(w.path, w.data))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if format == "source" {
		return nil
	}
	libData, err := os.ReadFile(built.libPath)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(output, "lib", built.libName), libData)
}

func normalizePythonWheelPlatform(tag string) (string, error) {
	tag = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "-", "_"))
	if tag == "" {
		return "", fmt.Errorf("python platform tag is empty")
	}
	if strings.Contains(tag, ".") {
		return "", fmt.Errorf("python platform tag %q is a compressed tag list; pass one normalized platform tag", tag)
	}
	for _, r := range tag {
		if r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return "", fmt.Errorf("invalid python platform tag %q", tag)
		}
	}
	return tag, nil
}

func isGeneratedText(data []byte) bool {
	header, _, hasNewline := bytes.Cut(data, []byte("\n"))
	if !hasNewline {
		return false
	}
	switch string(bytes.TrimSuffix(header, []byte("\r"))) {
	case "# Code generated by logos bind. DO NOT EDIT.",
		"// Code generated by logos bind. DO NOT EDIT.",
		"/* Code generated by logos bind. DO NOT EDIT. */":
		return true
	}
	return false
}

func checkGeneratedWritable(name string, data []byte) error {
	existing, err := os.ReadFile(name)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if bytes.Equal(existing, data) || isGeneratedText(existing) || (filepath.Base(name) == "package.json" && bytes.Contains(existing, []byte("\"_logosBindGenerated\""))) {
		return nil
	}
	return fmt.Errorf("%s already exists and is not owned by logos bind; remove it or use a clean output directory", name)
}

type generatedWrite struct {
	path string
	data []byte
}

func preflightGeneratedWrites(writes []generatedWrite) error {
	for _, w := range writes {
		if err := checkGeneratedWritable(w.path, w.data); err != nil {
			return err
		}
	}
	return nil
}

func removeGeneratedFile(name string) error {
	data, err := os.ReadFile(name)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !isGeneratedText(data) {
		return nil
	}
	return os.Remove(name)
}

func macOSVersionParts(encoded uint32) (uint32, uint32) {
	return encoded >> 16, (encoded >> 8) & 0xff
}

func machoMinimumMacOSVersion(name string) (uint32, error) {
	f, err := macho.Open(name)
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = f.Close()
	}()

	const (
		lcVersionMinMacosx = 0x24
		lcBuildVersion     = 0x32
		platformMacOS      = 1
	)
	var best uint32
	for _, load := range f.Loads {
		raw, ok := load.(macho.LoadBytes)
		if !ok || len(raw) < 16 {
			continue
		}
		cmd := f.ByteOrder.Uint32(raw[0:4])
		var version uint32
		switch cmd {
		case lcVersionMinMacosx:
			version = f.ByteOrder.Uint32(raw[8:12])
		case lcBuildVersion:
			if len(raw) < 24 || f.ByteOrder.Uint32(raw[8:12]) != platformMacOS {
				continue
			}
			version = f.ByteOrder.Uint32(raw[12:16])
		default:
			continue
		}
		if version > best {
			best = version
		}
	}
	if best == 0 {
		return 0, fmt.Errorf("no macOS minimum version load command")
	}
	return best, nil
}

func pythonWheelPlatformForLibrary(built *nativeBuildOutput) (string, error) {
	if built.pythonPlatform != "" {
		return normalizePythonWheelPlatform(built.pythonPlatform)
	}
	if built.goos != "darwin" {
		return pythonWheelPlatform(built.goos, built.goarch), nil
	}
	version, err := machoMinimumMacOSVersion(built.libPath)
	if err != nil {
		return "", fmt.Errorf("cannot determine the macOS deployment target of %s: %v; pass -python-platform", built.libPath, err)
	}
	major, minor := macOSVersionParts(version)
	if major >= 11 && minor != 0 {
		major++
		minor = 0
	}
	arch := built.goarch
	if arch == "amd64" {
		arch = "x86_64"
	}
	return fmt.Sprintf("macosx_%d_%d_%s", major, minor, arch), nil
}

func writePythonTarget(output, format string, schema *nativeSchema, built *nativeBuildOutput) error {
	art := generatePythonBindings(schema)
	pkgOut := filepath.Join(output, art.PkgDir)
	if format == "source" {
		for _, name := range []string{
			"lib" + schema.Library + ".so",
			"lib" + schema.Library + ".dylib",
			schema.Library + ".dll",
			"lib" + schema.Library + ".dll",
		} {
			path := filepath.Join(pkgOut, name)
			if _, err := os.Stat(path); err == nil {
				return fmt.Errorf("source regeneration found stale native library %s; remove it or use a clean output directory", path)
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}
	if format == "shared" {
		platformTag, err := pythonWheelPlatformForLibrary(built)
		if err != nil {
			return err
		}
		if platformTag == "" {
			return fmt.Errorf("cannot determine a Python wheel platform tag for %s/%s; pass -python-platform", built.goos, built.goarch)
		}
		art = generatePythonBindingsForWheelTag(schema, platformTag)
	}
	writes := []generatedWrite{
		{path: filepath.Join(output, "pyproject.toml"), data: art.PyProjectToml},
		{path: filepath.Join(pkgOut, "__init__.py"), data: art.InitPy},
		{path: filepath.Join(pkgOut, "_ffi.py"), data: art.FfiPy},
		{path: filepath.Join(pkgOut, "py.typed"), data: art.PyTyped},
	}
	if format != "source" && len(art.SetupPy) != 0 {
		writes = append(writes, generatedWrite{path: filepath.Join(output, "setup.py"), data: art.SetupPy})
	}
	if format == "source" {
		writes = append(writes, generatedWrite{path: filepath.Join(output, "bridge", "bridge.go"), data: built.bridge})
	}
	if err := preflightGeneratedWrites(writes); err != nil {
		return err
	}
	var errs []error
	for _, w := range writes {
		errs = append(errs, writeFile(w.path, w.data))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if format == "source" {
		if err := removeGeneratedFile(filepath.Join(output, "setup.py")); err != nil {
			return err
		}
		return nil
	}
	libData, err := os.ReadFile(built.libPath)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(pkgOut, built.libName), libData)
}

func writeNodeJSTarget(output, format string, art *nodejsArtifacts, built *nativeBuildOutput) error {
	files := []struct {
		name string
		data []byte
	}{
		{filepath.Join(output, "package.json"), art.PackageJSON},
		{filepath.Join(output, "index.js"), art.IndexJS},
		{filepath.Join(output, "index.mjs"), art.IndexMJS},
		{filepath.Join(output, "index.d.ts"), art.IndexDTS},
	}
	if format == "source" {
		files = append(files,
			struct {
				name string
				data []byte
			}{filepath.Join(output, "bridge", "bridge.go"), built.bridge},
			struct {
				name string
				data []byte
			}{filepath.Join(output, "bridge", "napi_shim.c"), art.NapiShimC},
		)
	}
	for _, file := range files {
		if err := checkGeneratedWritable(file.name, file.data); err != nil {
			return err
		}
	}
	addonPath := filepath.Join(output, art.AddonName)
	if format != "source" {
		if existing, err := os.ReadFile(addonPath); err == nil {
			manifest, manifestErr := os.ReadFile(filepath.Join(output, "package.json"))
			owned := manifestErr == nil && bytes.Contains(manifest, []byte("\"_logosBindGenerated\""))
			libData, readErr := os.ReadFile(built.libPath)
			if readErr != nil {
				return readErr
			}
			if !owned && !bytes.Equal(existing, libData) {
				return fmt.Errorf("%s already exists and is not owned by logos bind", addonPath)
			}
		}
	}
	for _, file := range files {
		if err := writeFile(file.name, file.data); err != nil {
			return err
		}
	}
	if format == "source" {
		return nil
	}
	libData, err := os.ReadFile(built.libPath)
	if err != nil {
		return err
	}
	return writeFile(addonPath, libData)
}

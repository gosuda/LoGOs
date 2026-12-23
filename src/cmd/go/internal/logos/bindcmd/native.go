// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"context"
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

func isNativeTarget(target string) bool {
	switch target {
	case "c", "cpp", "rust", "python":
		return true
	}
	return false
}

func canonicalTarget(target string) string {
	switch target {
	case "c++":
		return "cpp"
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

	if format != "source" {
		libPath, err := buildNativeBridge(ctx, work, goos, goarch, format, schema.ImportPath, schema.Library, roots, bridgeSrc, nil, nil)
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
	art := generateCppBindings(schema)
	err := errors.Join(
		writeFile(filepath.Join(output, "include", art.HeaderName), art.Header),
		writeFile(filepath.Join(output, "include", art.CHeaderName), art.CHeader),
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

func writeRustTarget(output, format string, schema *nativeSchema, built *nativeBuildOutput) error {
	art := generateRustBindings(schema, format)
	if format == "source" {
		for _, name := range []string{
			"lib" + schema.Library + ".a",
			"lib" + schema.Library + ".so",
			"lib" + schema.Library + ".dylib",
			schema.Library + ".dll",
		} {
			path := filepath.Join(output, "lib", name)
			if _, err := os.Stat(path); err == nil {
				return fmt.Errorf("source regeneration found stale native library %s; remove it or use a clean output directory", path)
			} else if !os.IsNotExist(err) {
				return err
			}
		}
	}
	err := errors.Join(
		writeFile(filepath.Join(output, "Cargo.toml"), art.CargoToml),
		writeFile(filepath.Join(output, "build.rs"), art.BuildRs),
		writeFile(filepath.Join(output, "src", "lib.rs"), art.LibRs),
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

func removeGeneratedFile(name string) error {
	data, err := os.ReadFile(name)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	header, _, hasNewline := bytes.Cut(data, []byte("\n"))
	if !hasNewline || !bytes.Equal(bytes.TrimSuffix(header, []byte("\r")), []byte("# Code generated by logos bind. DO NOT EDIT.")) {
		return nil
	}
	return os.Remove(name)
}

func writePythonTarget(output, format string, schema *nativeSchema, built *nativeBuildOutput) error {
	art := generatePythonBindings(schema)
	if format == "shared" {
		platformTag := pythonWheelPlatform(built.goos, built.goarch)
		if built.pythonPlatform != "" {
			var err error
			platformTag, err = normalizePythonWheelPlatform(built.pythonPlatform)
			if err != nil {
				return err
			}
		}
		if platformTag == "" {
			return fmt.Errorf("cannot determine a Python wheel platform tag for %s/%s; pass -python-platform", built.goos, built.goarch)
		}
		art = generatePythonBindingsForWheelTag(schema, platformTag)
	}
	pkgOut := filepath.Join(output, art.PkgDir)
	err := errors.Join(
		writeFile(filepath.Join(output, "pyproject.toml"), art.PyProjectToml),
		writeFile(filepath.Join(pkgOut, "__init__.py"), art.InitPy),
		writeFile(filepath.Join(pkgOut, "_ffi.py"), art.FfiPy),
		writeFile(filepath.Join(pkgOut, "py.typed"), art.PyTyped),
	)
	if err == nil && len(art.SetupPy) != 0 {
		err = writeFile(filepath.Join(output, "setup.py"), art.SetupPy)
	}
	if err != nil {
		return err
	}
	if format == "source" {
		if err := removeGeneratedFile(filepath.Join(output, "setup.py")); err != nil {
			return err
		}
		return writeFile(filepath.Join(output, "bridge", "bridge.go"), built.bridge)
	}
	libData, err := os.ReadFile(built.libPath)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(pkgOut, built.libName), libData)
}

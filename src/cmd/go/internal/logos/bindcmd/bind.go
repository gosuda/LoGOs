// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package bindcmd implements logos bind: static binary FFI bridge and
// idiomatic Swift/Kotlin mobile binding generation for Go and LoGOs packages.
package bindcmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/load"
	"cmd/go/internal/logos/config"
	"cmd/go/internal/logos/settings"
	"cmd/go/internal/modload"
	"cmd/go/internal/work"
	"cmd/internal/logos/bindir"
)

// CmdBind implements the logos bind subcommand.
var CmdBind = &base.Command{
	UsageLine: "logos bind [-target=all|ios|android] [-format=source|c-shared|c-archive] [-o DIR] [-prefix PREFIX] [--emit-go=DIR] [package]",
	Short:     "generate native mobile FFI bridges and Swift/Kotlin bindings",
	Long: `
Bind extracts the exported types, options, closed unions, stateful handles,
and functions of a Go or LoGOs package and generates a zero-reflection static
binary FFI bridge alongside idiomatic Swift (iOS) and Kotlin + JNI (Android)
bindings.

Flags:

	-target=all|ios|android
		select host bindings to emit (default "all").
	-format=source|c-shared|c-archive
		"source" writes the Go CGo bridge, C header, and Swift/Kotlin
		sources into -o DIR. "c-shared" and "c-archive" additionally
		compile the shared library or static archive into DIR/lib.
	-o DIR
		output directory for generated bindings and compiled libraries
		(required unless --emit-go is set).
	-prefix PREFIX
		C/Swift/Kotlin symbol prefix (defaults to the PascalCase package name).
	-emit-go=DIR
		write a pure-Go ejected copy of the main module to DIR together
		with the pure-Go FFI bridge and Swift/Kotlin bindings under
		DIR/_logos_bind so upstream Go 1.27.5+ can build the mobile library.
	`,
}

type bindFlags struct {
	target string
	format string
	outDir string
	prefix string
	emitGo string
}

var flags bindFlags

// Register attaches CmdBind to the logos root command without an init function.
func Register(root *base.Command) {
	CmdBind.Run = runBind
	CmdBind.Flag.StringVar(&flags.target, "target", "all", "")
	CmdBind.Flag.StringVar(&flags.format, "format", "source", "")
	CmdBind.Flag.StringVar(&flags.outDir, "o", "", "")
	CmdBind.Flag.StringVar(&flags.prefix, "prefix", "", "")
	CmdBind.Flag.StringVar(&flags.emitGo, "emit-go", "", "")
	base.AddChdirFlag(&CmdBind.Flag)
	root.Commands = append(root.Commands, CmdBind)
}

func runBind(ctx context.Context, _ *base.Command, args []string) {
	if len(args) > 1 {
		base.Fatalf("logos bind: expected at most one target package, got %d", len(args))
	}
	pkgArg := "."
	if len(args) == 1 {
		pkgArg = args[0]
	}
	if err := validateBindFlags(&flags); err != nil {
		base.Fatalf("logos bind: %v", err)
	}

	schema, targetPkg, modRoots, err := loadAndExtractSchema(ctx, pkgArg)
	if err != nil {
		base.Fatalf("logos bind: %v", err)
	}
	prefix := cmp.Or(flags.prefix, bindir.DefaultPrefix(schema.PackageName))

	if flags.emitGo != "" {
		if err := runEjectSubprocess(ctx, flags.emitGo); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		bindDir := filepath.Join(flags.emitGo, "_logos_bind")
		if err := emitBindTree(schema, prefix, flags.target, bindDir, true, flags.emitGo); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		if flags.outDir == "" {
			return
		}
	}

	if err := emitBindTree(schema, prefix, flags.target, flags.outDir, false, ""); err != nil {
		base.Fatalf("logos bind: %v", err)
	}

	if flags.format == "c-shared" || flags.format == "c-archive" {
		if err := compileBoundArchive(ctx, prefix, flags.target, flags.format, flags.outDir, targetPkg, modRoots); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
	}
}

func runEjectSubprocess(ctx context.Context, dir string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate logos executable: %w", err)
	}
	cmd := exec.CommandContext(ctx, exe, "eject", "-o", dir)
	cmd.Args[0] = "logos"
	cmd.Env = cfg.SelfEnv(os.Environ())
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("eject module to %s: %w", dir, err)
	}
	return nil
}

func validateBindFlags(f *bindFlags) error {
	switch f.target {
	case "all", "ios", "android":
	default:
		return fmt.Errorf("invalid -target %q (want all, ios, or android)", f.target)
	}
	switch f.format {
	case "source", "c-shared", "c-archive":
	default:
		return fmt.Errorf("invalid -format %q (want source, c-shared, or c-archive)", f.format)
	}
	if f.outDir == "" && f.emitGo == "" {
		return errors.New("missing -o DIR (or --emit-go=DIR)")
	}
	return nil
}

func loadAndExtractSchema(ctx context.Context, pkgArg string) (*bindir.Schema, *load.Package, []string, error) {
	moduleLoader := modload.NewLoader()
	moduleLoader.InitWorkfile()
	work.BuildInit(moduleLoader)

	pkgs := load.PackagesAndErrors(moduleLoader, ctx, load.PackageOpts{AutoVCS: false}, []string{pkgArg})
	load.CheckPackageErrors(pkgs)
	if len(pkgs) != 1 {
		return nil, nil, nil, fmt.Errorf("expected one package for %q, found %d", pkgArg, len(pkgs))
	}
	target := pkgs[0]
	if len(target.GoFiles)+len(target.CgoFiles) == 0 {
		return nil, nil, nil, fmt.Errorf("package %s has no Go or LoGOs source files", target.ImportPath)
	}

	// Build export data for transitive dependencies so compile -logos.mode=bind
	// resolves every imported package cleanly.
	b := work.NewBuilder("", moduleLoader.VendorDirOrEmpty)
	defer func() {
		if closeErr := b.Close(); closeErr != nil {
			base.Fatal(closeErr)
		}
	}()
	b.IsCmdList = true
	b.NeedExport = true
	root := &work.Action{Mode: "logos bind deps"}
	allPkgs := load.PackageList([]*load.Package{target})
	for _, p := range allPkgs {
		if p == target {
			continue
		}
		if len(p.GoFiles)+len(p.CgoFiles) > 0 {
			root.Deps = append(root.Deps, b.AutoAction(moduleLoader, work.ModeInstall, work.ModeInstall, p))
		}
	}
	if len(root.Deps) > 0 {
		b.Do(ctx, root)
	}

	exports := make(map[string]string, len(allPkgs))
	for _, p := range allPkgs {
		if p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
	}

	stage, err := os.MkdirTemp("", "logosbind-schema-*")
	if err != nil {
		return nil, nil, nil, fmt.Errorf("create schema work directory: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(stage)
	}()

	importcfg := filepath.Join(stage, "importcfg")
	var icfg strings.Builder
	for _, imp := range slices.Sorted(maps.Keys(exports)) {
		fmt.Fprintf(&icfg, "packagefile %s=%s\n", imp, exports[imp])
	}
	if err := os.WriteFile(importcfg, []byte(icfg.String()), 0o600); err != nil {
		return nil, nil, nil, fmt.Errorf("write importcfg: %w", err)
	}

	schemaPath := filepath.Join(stage, "schema.json")
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("locate logos executable: %w", err)
	}

	sources := make([]string, 0, len(target.GoFiles)+len(target.CgoFiles))
	for _, name := range target.GoFiles {
		sources = append(sources, filepath.Join(target.Dir, name))
	}
	for _, name := range target.CgoFiles {
		sources = append(sources, filepath.Join(target.Dir, name))
	}

	compileArgs := []string{
		"tool", "compile",
		"-p", target.ImportPath,
		"-importcfg", importcfg,
		"-logos.mode=bind",
		"-logos.bindout=" + schemaPath,
		"-o", filepath.Join(stage, "pkg.a"),
	}
	compileArgs = append(compileArgs, sources...)
	cmd := exec.CommandContext(ctx, exe, compileArgs...)
	cmd.Args[0] = "logos"
	cmd.Dir = target.Dir
	cmd.Env = cfg.SelfEnv(bindCompileEnv(target))
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return nil, nil, nil, fmt.Errorf("extract binding schema for %s: %w", target.ImportPath, err)
	}

	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read extracted schema: %w", err)
	}
	var schema bindir.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, nil, nil, fmt.Errorf("parse extracted schema: %w", err)
	}
	if err := schema.Validate(); err != nil {
		return nil, nil, nil, err
	}

	var modRoots []string
	if moduleLoader.MainModules != nil {
		for _, mv := range moduleLoader.MainModules.Versions() {
			if dir := moduleLoader.MainModules.ModRoot(mv); dir != "" {
				modRoots = append(modRoots, dir)
			}
		}
	}
	if len(modRoots) == 0 && target.Module != nil && target.Module.Dir != "" {
		modRoots = append(modRoots, target.Module.Dir)
	}
	slices.Sort(modRoots)
	return &schema, target, modRoots, nil
}

func bindCompileEnv(p *load.Package) []string {
	overrides := map[string]string{
		"GOEXPERIMENT": cfg.Getenv("GOEXPERIMENT"),
		"CGO_ENABLED":  cfg.Getenv("CGO_ENABLED"),
	}
	var targetCPU string
	if p.Module != nil && p.Module.Dir != "" {
		m := settings.ModuleAt(p.Module.Dir)
		if m.Err == nil && m.File != nil {
			targetCPU = m.File.Build.TargetCPU
		}
	}
	amd64, arm64 := config.ArchLevels(targetCPU)
	if os.Getenv("GOAMD64") == "" {
		overrides["GOAMD64"] = cmp.Or(cfg.Getenv("GOAMD64"), amd64)
	}
	if os.Getenv("GOARM64") == "" {
		overrides["GOARM64"] = cmp.Or(cfg.Getenv("GOARM64"), arm64)
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, drop := overrides[k]; drop {
			continue
		}
		env = append(env, kv)
	}
	for _, k := range slices.Sorted(maps.Keys(overrides)) {
		env = append(env, k+"="+overrides[k])
	}
	return env
}

func emitBindTree(schema *bindir.Schema, prefix, target, outDir string, ejected bool, ejectedRoot string) error {
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	bridge, err := GenerateGoBridge(schema, prefix, ejected)
	if err != nil {
		return err
	}

	goDir := filepath.Join(absOut, "go")
	if err := os.MkdirAll(goDir, 0o755); err != nil {
		return fmt.Errorf("create bridge directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "wire.go"), bridge.WireGo, 0o644); err != nil {
		return fmt.Errorf("write wire.go: %w", err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "bridge_cgo.go"), bridge.BridgeCgoGo, 0o644); err != nil {
		return fmt.Errorf("write bridge_cgo.go: %w", err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "handle_cgo.go"), bridge.HandleCgoGo, 0o644); err != nil {
		return fmt.Errorf("write handle_cgo.go: %w", err)
	}
	if err := os.WriteFile(filepath.Join(goDir, "handle_nocgo.go"), bridge.HandlePure, 0o644); err != nil {
		return fmt.Errorf("write handle_nocgo.go: %w", err)
	}
	if ejected {
		goMod, err := renderEjectedBridgeGoMod(ejectedRoot)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(goDir, "go.mod"), goMod, 0o644); err != nil {
			return fmt.Errorf("write ejected bridge go.mod: %w", err)
		}
	} else {
		goMod := renderSourceBridgeGoMod(schema.ImportPath)
		if err := os.WriteFile(filepath.Join(goDir, "go.mod"), goMod, 0o644); err != nil {
			return fmt.Errorf("write bridge go.mod: %w", err)
		}
	}

	headerName := "C" + bindir.DefaultPrefix(prefix) + ".h"
	includeDir := filepath.Join(absOut, "include")
	if err := os.MkdirAll(includeDir, 0o755); err != nil {
		return fmt.Errorf("create include directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(includeDir, headerName), bridge.CHeader, 0o644); err != nil {
		return fmt.Errorf("write C header: %w", err)
	}

	if target == "all" || target == "ios" {
		sw, err := GenerateSwift(schema, prefix)
		if err != nil {
			return err
		}
		swiftDir := filepath.Join(absOut, "ios")
		cModDir := filepath.Join(swiftDir, sw.CModuleName)
		if err := os.MkdirAll(cModDir, 0o755); err != nil {
			return fmt.Errorf("create ios directory: %w", err)
		}
		if err := os.WriteFile(filepath.Join(swiftDir, bindir.DefaultPrefix(prefix)+".swift"), sw.SwiftSource, 0o644); err != nil {
			return fmt.Errorf("write Swift bindings: %w", err)
		}
		if err := os.WriteFile(filepath.Join(cModDir, sw.HeaderName), bridge.CHeader, 0o644); err != nil {
			return fmt.Errorf("write Swift module header: %w", err)
		}
		if err := os.WriteFile(filepath.Join(cModDir, "module.modulemap"), sw.ModuleMap, 0o644); err != nil {
			return fmt.Errorf("write module.modulemap: %w", err)
		}
	}

	if target == "all" || target == "android" {
		kt, err := GenerateKotlin(schema, prefix)
		if err != nil {
			return err
		}
		ktPkgRel := filepath.FromSlash(strings.ReplaceAll(kt.KotlinPkg, ".", "/"))
		ktDir := filepath.Join(absOut, "android", "kotlin", ktPkgRel)
		jniDir := filepath.Join(absOut, "android", "jni")
		if err := os.MkdirAll(ktDir, 0o755); err != nil {
			return fmt.Errorf("create kotlin directory: %w", err)
		}
		if err := os.MkdirAll(jniDir, 0o755); err != nil {
			return fmt.Errorf("create jni directory: %w", err)
		}
		if err := os.WriteFile(filepath.Join(ktDir, bindir.DefaultPrefix(prefix)+".kt"), kt.KotlinSource, 0o644); err != nil {
			return fmt.Errorf("write Kotlin bindings: %w", err)
		}
		if err := os.WriteFile(filepath.Join(jniDir, headerName), bridge.CHeader, 0o644); err != nil {
			return fmt.Errorf("write JNI C header: %w", err)
		}
		if err := os.WriteFile(filepath.Join(jniDir, kt.LibBaseName+"_jni.c"), kt.JNICSource, 0o644); err != nil {
			return fmt.Errorf("write JNI C source: %w", err)
		}
	}

	return nil
}

func renderSourceBridgeGoMod(importPath string) []byte {
	return []byte(fmt.Sprintf("module logos.internal/mobilebind\n\ngo 1.27\n\nrequire %s v0.0.0\n", importPath))
}

func renderEjectedBridgeGoMod(ejectedRoot string) ([]byte, error) {
	absRoot, err := filepath.Abs(ejectedRoot)
	if err != nil {
		return nil, fmt.Errorf("resolve ejected root: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(absRoot, "go.mod"))
	if err != nil {
		return nil, fmt.Errorf("read ejected go.mod: %w", err)
	}
	mf, err := modfile.Parse("go.mod", raw, nil)
	if err != nil || mf.Module == nil {
		return nil, fmt.Errorf("parse ejected go.mod: %w", err)
	}
	goVer := "1.27.5"
	if mf.Go != nil && mf.Go.Version != "" {
		goVer = mf.Go.Version
	}
	var b strings.Builder
	b.WriteString("module logos.internal/mobilebind\n\n")
	fmt.Fprintf(&b, "go %s\n\n", goVer)
	fmt.Fprintf(&b, "require %s v0.0.0\n", mf.Module.Mod.Path)
	for _, req := range mf.Require {
		fmt.Fprintf(&b, "require %s %s\n", req.Mod.Path, req.Mod.Version)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "replace %s => ../..\n", mf.Module.Mod.Path)
	for _, rep := range mf.Replace {
		newPath := rep.New.Path
		if strings.HasPrefix(newPath, "./") || strings.HasPrefix(newPath, "../") {
			newPath = filepath.ToSlash(filepath.Join("../..", newPath))
		}
		if rep.New.Version != "" {
			fmt.Fprintf(&b, "replace %s => %s %s\n", rep.Old.Path, newPath, rep.New.Version)
		} else {
			fmt.Fprintf(&b, "replace %s => %s\n", rep.Old.Path, newPath)
		}
	}
	return []byte(b.String()), nil
}

func compileBoundArchive(ctx context.Context, prefix, target, buildMode, outDir string, targetPkg *load.Package, modRoots []string) error {
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	stage, err := os.MkdirTemp("", "logosbind-build-*")
	if err != nil {
		return fmt.Errorf("create build workspace: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(stage)
	}()

	bridgeDir := filepath.Join(stage, "bridge")
	if err := os.MkdirAll(bridgeDir, 0o755); err != nil {
		return fmt.Errorf("create stage bridge directory: %w", err)
	}

	srcGoDir := filepath.Join(absOut, "go")
	for _, name := range []string{"wire.go", "bridge_cgo.go", "handle_cgo.go", "handle_nocgo.go"} {
		data, err := os.ReadFile(filepath.Join(srcGoDir, name))
		if err != nil {
			return fmt.Errorf("read generated %s: %w", name, err)
		}
		if err := os.WriteFile(filepath.Join(bridgeDir, name), data, 0o644); err != nil {
			return fmt.Errorf("stage %s: %w", name, err)
		}
	}

	modStmt := "module logos.internal/mobilebind\n\ngo 1.27\n"
	if targetPkg.Module != nil && targetPkg.Module.Path != "" {
		modStmt += fmt.Sprintf("\nrequire %s v0.0.0\n", targetPkg.Module.Path)
	}
	if err := os.WriteFile(filepath.Join(bridgeDir, "go.mod"), []byte(modStmt), 0o644); err != nil {
		return fmt.Errorf("write stage go.mod: %w", err)
	}

	var workBuf strings.Builder
	workBuf.WriteString("go 1.27\n\nuse (\n\t./bridge\n")
	for _, r := range modRoots {
		fmt.Fprintf(&workBuf, "\t%s\n", strconv.Quote(filepath.ToSlash(r)))
	}
	workBuf.WriteString(")\n")
	workPath := filepath.Join(stage, "go.work")
	if err := os.WriteFile(workPath, []byte(workBuf.String()), 0o644); err != nil {
		return fmt.Errorf("write stage go.work: %w", err)
	}

	goos, goarch := resolveBindTargetOSArch(target)
	libDir := filepath.Join(absOut, "lib")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		return fmt.Errorf("create lib directory: %w", err)
	}
	libBase := "lib" + strings.ToLower(bindir.DefaultPrefix(prefix)) + "_logos_bind"
	ext := sharedExtFor(goos, buildMode)
	outLib := filepath.Join(libDir, libBase+ext)

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate logos executable: %w", err)
	}
	buildCmd := exec.CommandContext(ctx, exe,
		"build",
		"-C", bridgeDir,
		"-buildvcs=false",
		"-buildmode="+buildMode,
		"-o", outLib,
		".",
	)
	buildCmd.Args[0] = "logos"
	buildCmd.Env = withEnvOverrides(os.Environ(), map[string]string{
		"GOWORK":      workPath,
		"CGO_ENABLED": "1",
		"GOOS":        goos,
		"GOARCH":      goarch,
	})
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		return fmt.Errorf("compile %s (%s/%s): %w", buildMode, goos, goarch, err)
	}
	return nil
}

func resolveBindTargetOSArch(target string) (string, string) {
	goos := cfg.Goos
	goarch := cfg.Goarch
	switch target {
	case "android":
		if os.Getenv("GOOS") == "" {
			goos = "android"
		}
		if os.Getenv("GOARCH") == "" {
			goarch = "arm64"
		}
	case "ios":
		if os.Getenv("GOOS") == "" {
			goos = "ios"
		}
		if os.Getenv("GOARCH") == "" {
			goarch = "arm64"
		}
	}
	if goos == "" {
		goos = runtime.GOOS
	}
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	return goos, goarch
}

func sharedExtFor(goos, buildMode string) string {
	if buildMode == "c-archive" {
		return ".a"
	}
	switch goos {
	case "windows":
		return ".dll"
	case "darwin", "ios":
		return ".dylib"
	default:
		return ".so"
	}
}

func withEnvOverrides(baseEnv []string, overrides map[string]string) []string {
	out := make([]string, 0, len(baseEnv)+len(overrides))
	for _, kv := range baseEnv {
		k, _, _ := strings.Cut(kv, "=")
		if _, has := overrides[k]; has {
			continue
		}
		out = append(out, kv)
	}
	for _, k := range slices.Sorted(maps.Keys(overrides)) {
		out = append(out, k+"="+overrides[k])
	}
	return out
}

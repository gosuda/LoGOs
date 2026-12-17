// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package bindcmd implements logos bind: static binary FFI bridge, idiomatic
// Swift/Kotlin mobile binding generation, and multi-arch xcframework/aar packaging.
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
	"golang.org/x/mod/module"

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
	UsageLine: "logos bind [-target=all|ios|android] [-format=source|jni-source|c-shared|c-archive|xcframework|aar] [-mobile-profile=none|app|extension] [-o DIR] [-prefix PREFIX] [--emit-go=DIR] [package]",
	Short:     "generate native mobile FFI bridges, Swift/Kotlin bindings, and xcframework/aar archives",
	Long: `
Bind extracts the exported types, options, closed unions, stateful handles,
async context functions, and iter.Seq/iter.Seq2 streams of a Go or LoGOs
package and generates a zero-reflection static binary FFI bridge alongside
idiomatic Swift (iOS) and Kotlin + JNI (Android) bindings.

Flags:

	-target=all|ios|android
		select host bindings to emit (default "all").
	-format=source|jni-source|c-shared|c-archive|xcframework|aar
		"source" writes the Go CGo bridge, C header, and Swift/Kotlin
		sources into -o DIR. "jni-source" adds Android CMakeLists.txt
		and ProGuard rules. "c-shared" and "c-archive" compile the
		single-slice shared library or static archive into DIR/lib.
		"xcframework" builds multi-arch Apple static slices into
		DIR/<Prefix>LogosBind.xcframework (+ SwiftPM Package.swift).
		"aar" builds multi-ABI Android shared libraries into DIR/<lib>.aar
		and emits unstripped symbols to DIR/native-debug-symbols.zip.
	-mobile-profile=none|app|extension
		configure mobile GOMAXPROCS/GOMEMLIMIT tuning, TrimMemory hooks,
		and non-intrusive log/slog forwarding (default "app"; "extension"
		tunes memory limits for iOS App Extension Jetsam budgets).
	-android-abis LIST
		comma-separated Android ABIs for -format=aar (default "arm64-v8a,x86_64").
	-ios-archs LIST
		comma-separated Apple platform/arch slices for -format=xcframework
		(default "ios/arm64,ios-simulator/arm64,ios-simulator/amd64").
	-spm
		emit SwiftPM Package.swift and Sources/<Prefix> with -format=xcframework
		(default true).
	-ios-privacy
		emit reachability-driven iOS PrivacyInfo.xcprivacy (default true).
	-ios-privacy-reasons SPEC
		override or suppress Required Reason API codes ("Category=CODE1;CODE2,Other=none").
	-o DIR
		output directory for generated bindings and compiled archives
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
	target            string
	format            string
	mobileProfile     string
	androidABIs       string
	iosArchs          string
	spm               bool
	iosPrivacy        bool
	iosPrivacyReasons string
	outDir            string
	prefix            string
	emitGo            string
}

var flags bindFlags

// Register attaches CmdBind to the logos root command without an init function.
func Register(root *base.Command) {
	CmdBind.Run = runBind
	CmdBind.Flag.StringVar(&flags.target, "target", "all", "")
	CmdBind.Flag.StringVar(&flags.format, "format", "source", "")
	CmdBind.Flag.StringVar(&flags.mobileProfile, "mobile-profile", bindir.ProfileApp, "")
	CmdBind.Flag.StringVar(&flags.androidABIs, "android-abis", "arm64-v8a,x86_64", "")
	CmdBind.Flag.StringVar(&flags.iosArchs, "ios-archs", "ios/arm64,ios-simulator/arm64,ios-simulator/amd64", "")
	CmdBind.Flag.BoolVar(&flags.spm, "spm", true, "")
	CmdBind.Flag.BoolVar(&flags.iosPrivacy, "ios-privacy", true, "")
	CmdBind.Flag.StringVar(&flags.iosPrivacyReasons, "ios-privacy-reasons", "", "")
	CmdBind.Flag.StringVar(&flags.outDir, "o", "", "")
	CmdBind.Flag.StringVar(&flags.prefix, "prefix", "", "")
	CmdBind.Flag.StringVar(&flags.emitGo, "emit-go", "", "")
	base.AddChdirFlag(&CmdBind.Flag)
	root.Commands = append(root.Commands, CmdBind)
}

type emitTreeOptions struct {
	Prefix        string
	Target        string
	OutDir        string
	MobileProfile string
	Ejected       bool
	EjectedRoot   string
	PrivacyXML    []byte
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
	if flags.outDir != "" {
		if err := ensureSafeEmptyOutDir(flags.outDir); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
	}
	applyDefaultMobileBuildTarget(flags.target, flags.format)

	schema, targetPkg, allPkgs, modRoots, err := loadAndExtractSchema(ctx, pkgArg)
	if err != nil {
		base.Fatalf("logos bind: %v", err)
	}
	prefix := cmp.Or(flags.prefix, bindir.DefaultPrefix(schema.PackageName))

	var privacyXML []byte
	if flags.iosPrivacy {
		entries, err := DetectIOSPrivacyReasons(targetPkg, allPkgs, flags.iosPrivacyReasons)
		if err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		privacyXML = RenderIOSPrivacyManifest(entries)
	}

	if flags.emitGo != "" {
		if err := runEjectSubprocess(ctx, flags.emitGo); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		bindDir := filepath.Join(flags.emitGo, "_logos_bind")
		err := emitBindTree(schema, targetPkg, emitTreeOptions{
			Prefix:        prefix,
			Target:        flags.target,
			OutDir:        bindDir,
			MobileProfile: flags.mobileProfile,
			Ejected:       true,
			EjectedRoot:   flags.emitGo,
			PrivacyXML:    privacyXML,
		})
		if err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		if flags.outDir == "" {
			return
		}
	}

	err = emitBindTree(schema, targetPkg, emitTreeOptions{
		Prefix:        prefix,
		Target:        flags.target,
		OutDir:        flags.outDir,
		MobileProfile: flags.mobileProfile,
		PrivacyXML:    privacyXML,
	})
	if err != nil {
		base.Fatalf("logos bind: %v", err)
	}

	switch flags.format {
	case "source":
		return
	case "jni-source":
		kotlinPkg := deriveKotlinPackage(schema.ImportPath, schema.PackageName)
		if err := EmitJNISourceSupport(flags.outDir, prefix, kotlinPkg); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
	case "c-shared", "c-archive":
		if err := compileBoundArchive(ctx, prefix, flags.target, flags.format, flags.outDir, targetPkg, modRoots); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
	case "aar":
		if err := buildAndroidAAR(ctx, schema, prefix, flags.outDir, flags.androidABIs, targetPkg, modRoots); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
	case "xcframework":
		if err := buildIOSXCFramework(ctx, prefix, flags.outDir, flags.iosArchs, flags.spm, privacyXML, targetPkg, modRoots); err != nil {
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
	case "source", "jni-source", "c-shared", "c-archive", "xcframework", "aar":
	default:
		return fmt.Errorf("invalid -format %q (want source, jni-source, c-shared, c-archive, xcframework, or aar)", f.format)
	}
	profile := cmp.Or(f.mobileProfile, bindir.ProfileApp)
	switch profile {
	case bindir.ProfileNone, bindir.ProfileApp, bindir.ProfileExtension:
	default:
		return fmt.Errorf("invalid -mobile-profile %q (want none, app, or extension)", f.mobileProfile)
	}
	if (f.format == "aar" || f.format == "jni-source") && f.target == "ios" {
		return fmt.Errorf("-format=%s is incompatible with -target=ios", f.format)
	}
	if f.format == "xcframework" && f.target == "android" {
		return errors.New("-format=xcframework is incompatible with -target=android")
	}
	if f.format == "aar" {
		if _, err := ParseAndroidABIs(f.androidABIs); err != nil {
			return err
		}
	}
	if f.format == "xcframework" {
		if _, err := ParseIOSSlices(f.iosArchs); err != nil {
			return err
		}
	}
	if f.outDir == "" && f.emitGo == "" {
		return errors.New("missing -o DIR (or --emit-go=DIR)")
	}
	if f.outDir == "" && f.format != "source" {
		return fmt.Errorf("-format=%s requires -o DIR", f.format)
	}
	return nil
}

func loadAndExtractSchema(ctx context.Context, pkgArg string) (*bindir.Schema, *load.Package, []*load.Package, []string, error) {
	moduleLoader := modload.NewLoader()
	moduleLoader.InitWorkfile()
	work.BuildInit(moduleLoader)

	pkgs := load.PackagesAndErrors(moduleLoader, ctx, load.PackageOpts{AutoVCS: false}, []string{pkgArg})
	load.CheckPackageErrors(pkgs)
	if len(pkgs) != 1 {
		return nil, nil, nil, nil, fmt.Errorf("expected one package for %q, found %d", pkgArg, len(pkgs))
	}
	target := pkgs[0]
	if len(target.GoFiles)+len(target.CgoFiles) == 0 {
		return nil, nil, nil, nil, fmt.Errorf("package %s has no Go or LoGOs source files", target.ImportPath)
	}
	if len(target.CgoFiles) > 0 && !cfg.BuildContext.CgoEnabled {
		return nil, nil, nil, nil, fmt.Errorf("package %s uses cgo; set CGO_ENABLED=1 to extract bindings", target.ImportPath)
	}

	// Build export data for transitive dependencies (and cgo-translated target
	// files when target uses CgoFiles) so compile -logos.mode=bind resolves cleanly.
	b := work.NewBuilder("", moduleLoader.VendorDirOrEmpty)
	defer func() {
		if closeErr := b.Close(); closeErr != nil {
			base.Fatal(closeErr)
		}
	}()
	b.IsCmdList = true
	b.NeedExport = true
	b.NeedCompiledGoFiles = len(target.CgoFiles) > 0
	root := &work.Action{Mode: "logos bind deps"}
	allPkgs := load.PackageList([]*load.Package{target})
	for _, p := range allPkgs {
		if p == target && len(target.CgoFiles) == 0 {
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
		if p != target && p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
	}

	stage, err := os.MkdirTemp("", "logosbind-schema-*")
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("create schema work directory: %w", err)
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
		return nil, nil, nil, nil, fmt.Errorf("write importcfg: %w", err)
	}

	schemaPath := filepath.Join(stage, "schema.json")
	exe, err := os.Executable()
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("locate logos executable: %w", err)
	}

	var sources []string
	if len(target.CgoFiles) > 0 {
		if len(target.CompiledGoFiles) == 0 {
			return nil, nil, nil, nil, fmt.Errorf("failed to translate cgo files for %s", target.ImportPath)
		}
		sources = slices.Clone(target.CompiledGoFiles)
	} else {
		sources = make([]string, 0, len(target.GoFiles))
		for _, name := range target.GoFiles {
			sources = append(sources, filepath.Join(target.Dir, name))
		}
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
		return nil, nil, nil, nil, fmt.Errorf("extract binding schema for %s: %w", target.ImportPath, err)
	}

	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read extracted schema: %w", err)
	}
	var schema bindir.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, nil, nil, nil, fmt.Errorf("parse extracted schema: %w", err)
	}
	if err := schema.Validate(); err != nil {
		return nil, nil, nil, nil, err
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
	return &schema, target, allPkgs, modRoots, nil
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

func emitBindTree(schema *bindir.Schema, targetPkg *load.Package, opts emitTreeOptions) error {
	absOut, err := filepath.Abs(opts.OutDir)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	if err := ensureSafeEmptyOutDir(absOut); err != nil {
		return err
	}
	profile := cmp.Or(opts.MobileProfile, bindir.ProfileApp)
	bridge, err := GenerateGoBridge(schema, GoBridgeOptions{
		Prefix:        opts.Prefix,
		Ejected:       opts.Ejected,
		MobileProfile: profile,
	})
	if err != nil {
		return err
	}

	goDir := filepath.Join(absOut, "go")
	if err := os.MkdirAll(goDir, 0o755); err != nil {
		return fmt.Errorf("create bridge directory: %w", err)
	}
	goFiles := []struct {
		name string
		data []byte
	}{
		{"wire.go", bridge.WireGo},
		{"bridge_cgo.go", bridge.BridgeCgoGo},
		{"handle_cgo.go", bridge.HandleCgoGo},
		{"handle_nocgo.go", bridge.HandlePure},
		{"mobile_slog_android.go", bridge.MobileSlogAndroid},
		{"mobile_slog_darwin.go", bridge.MobileSlogDarwin},
	}
	for _, gf := range goFiles {
		if err := os.WriteFile(filepath.Join(goDir, gf.name), gf.data, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", gf.name, err)
		}
	}
	if opts.Ejected {
		goMod, err := renderEjectedBridgeGoMod(opts.EjectedRoot)
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(goDir, "go.mod"), goMod, 0o644); err != nil {
			return fmt.Errorf("write ejected bridge go.mod: %w", err)
		}
	} else {
		goMod := renderSourceBridgeGoMod(goDir, schema, targetPkg)
		if err := os.WriteFile(filepath.Join(goDir, "go.mod"), goMod, 0o644); err != nil {
			return fmt.Errorf("write bridge go.mod: %w", err)
		}
	}

	headerName := "C" + bindir.DefaultPrefix(opts.Prefix) + ".h"
	includeDir := filepath.Join(absOut, "include")
	if err := os.MkdirAll(includeDir, 0o755); err != nil {
		return fmt.Errorf("create include directory: %w", err)
	}
	if err := os.WriteFile(filepath.Join(includeDir, headerName), bridge.CHeader, 0o644); err != nil {
		return fmt.Errorf("write C header: %w", err)
	}

	if opts.Target == "all" || opts.Target == "ios" {
		sw, err := GenerateSwift(schema, opts.Prefix, profile)
		if err != nil {
			return err
		}
		swiftDir := filepath.Join(absOut, "ios")
		cModDir := filepath.Join(swiftDir, sw.CModuleName)
		if err := os.MkdirAll(cModDir, 0o755); err != nil {
			return fmt.Errorf("create ios directory: %w", err)
		}
		if err := os.WriteFile(filepath.Join(swiftDir, bindir.DefaultPrefix(opts.Prefix)+".swift"), sw.SwiftSource, 0o644); err != nil {
			return fmt.Errorf("write Swift bindings: %w", err)
		}
		if err := os.WriteFile(filepath.Join(cModDir, sw.HeaderName), bridge.CHeader, 0o644); err != nil {
			return fmt.Errorf("write Swift module header: %w", err)
		}
		if err := os.WriteFile(filepath.Join(cModDir, "module.modulemap"), sw.ModuleMap, 0o644); err != nil {
			return fmt.Errorf("write module.modulemap: %w", err)
		}
		if len(opts.PrivacyXML) > 0 {
			if err := os.WriteFile(filepath.Join(swiftDir, "PrivacyInfo.xcprivacy"), opts.PrivacyXML, 0o644); err != nil {
				return fmt.Errorf("write PrivacyInfo.xcprivacy: %w", err)
			}
		}
	}

	if opts.Target == "all" || opts.Target == "android" {
		kt, err := GenerateKotlin(schema, opts.Prefix)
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
		if err := os.WriteFile(filepath.Join(ktDir, bindir.DefaultPrefix(opts.Prefix)+".kt"), kt.KotlinSource, 0o644); err != nil {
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

func placeholderModuleVersion(modPath string) string {
	_, pathMajor, ok := module.SplitPathVersion(modPath)
	if ok && len(pathMajor) >= 3 && strings.HasPrefix(pathMajor, "/v") {
		return strings.TrimPrefix(pathMajor, "/") + ".0.0"
	}
	return "v0.0.0"
}

func ensureSafeEmptyOutDir(outDir string) error {
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	vol := filepath.VolumeName(absOut)
	rel := strings.TrimPrefix(absOut[len(vol):], string(filepath.Separator))
	cur := vol + string(filepath.Separator)
	if rel != "" {
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			if part == "" {
				continue
			}
			cur = filepath.Join(cur, part)
			fi, statErr := os.Lstat(cur)
			if errors.Is(statErr, os.ErrNotExist) {
				break
			}
			if statErr != nil {
				return fmt.Errorf("inspect output path %s: %w", cur, statErr)
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("refusing output path %s traversing symbolic link", cur)
			}
			if !fi.IsDir() {
				return fmt.Errorf("output path %s exists and is not a directory", cur)
			}
		}
	}
	entries, err := os.ReadDir(absOut)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read output directory %s: %w", absOut, err)
	}
	if len(entries) > 0 {
		return fmt.Errorf("output directory %s already exists and is not empty", absOut)
	}
	return nil
}

func renderSourceBridgeGoMod(goDir string, schema *bindir.Schema, targetPkg *load.Package) []byte {
	modPath := schema.ImportPath
	modDir := ""
	if targetPkg != nil && targetPkg.Module != nil && targetPkg.Module.Path != "" {
		modPath = targetPkg.Module.Path
		modDir = targetPkg.Module.Dir
	}
	ver := placeholderModuleVersion(modPath)
	var b strings.Builder
	b.WriteString("module logos.internal/mobilebind\n\ngo 1.27\n\n")
	fmt.Fprintf(&b, "require %s %s\n", modPath, ver)
	if modDir != "" {
		repTarget := modDir
		if rel, err := filepath.Rel(goDir, modDir); err == nil {
			repTarget = rel
		}
		repTarget = filepath.ToSlash(repTarget)
		if !strings.HasPrefix(repTarget, ".") && !strings.HasPrefix(repTarget, "/") && !strings.Contains(repTarget, ":") {
			repTarget = "./" + repTarget
		}
		fmt.Fprintf(&b, "\nreplace %s => %s\n", modPath, strconv.Quote(repTarget))
	}
	return []byte(b.String())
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
	fmt.Fprintf(&b, "require %s %s\n", mf.Module.Mod.Path, placeholderModuleVersion(mf.Module.Mod.Path))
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

func stageBridgeWorkspace(absOut string, targetPkg *load.Package, modRoots []string, includeJNI bool) (stage, bridgeDir, workPath string, err error) {
	stage, err = os.MkdirTemp("", "logosbind-build-*")
	if err != nil {
		return "", "", "", fmt.Errorf("create build workspace: %w", err)
	}
	cleanupOnErr := true
	defer func() {
		if cleanupOnErr {
			_ = os.RemoveAll(stage)
		}
	}()

	bridgeDir = filepath.Join(stage, "bridge")
	if err := os.MkdirAll(bridgeDir, 0o755); err != nil {
		return "", "", "", fmt.Errorf("create stage bridge directory: %w", err)
	}

	srcGoDir := filepath.Join(absOut, "go")
	for _, name := range []string{
		"wire.go",
		"bridge_cgo.go",
		"handle_cgo.go",
		"handle_nocgo.go",
		"mobile_slog_android.go",
		"mobile_slog_darwin.go",
	} {
		data, readErr := os.ReadFile(filepath.Join(srcGoDir, name))
		if readErr != nil {
			return "", "", "", fmt.Errorf("read generated %s: %w", name, readErr)
		}
		if writeErr := os.WriteFile(filepath.Join(bridgeDir, name), data, 0o644); writeErr != nil {
			return "", "", "", fmt.Errorf("stage %s: %w", name, writeErr)
		}
	}

	if includeJNI {
		jniSrcDir := filepath.Join(absOut, "android", "jni")
		if entries, dirErr := os.ReadDir(jniSrcDir); dirErr == nil {
			for _, ent := range entries {
				if ent.IsDir() {
					continue
				}
				ext := filepath.Ext(ent.Name())
				if ext != ".c" && ext != ".h" {
					continue
				}
				data, readErr := os.ReadFile(filepath.Join(jniSrcDir, ent.Name()))
				if readErr != nil {
					return "", "", "", fmt.Errorf("read generated JNI %s: %w", ent.Name(), readErr)
				}
				if writeErr := os.WriteFile(filepath.Join(bridgeDir, ent.Name()), data, 0o644); writeErr != nil {
					return "", "", "", fmt.Errorf("stage JNI %s: %w", ent.Name(), writeErr)
				}
			}
		}
	}

	modStmt := "module logos.internal/mobilebind\n\ngo 1.27\n"
	if targetPkg != nil && targetPkg.Module != nil && targetPkg.Module.Path != "" {
		modStmt += fmt.Sprintf("\nrequire %s %s\n", targetPkg.Module.Path, placeholderModuleVersion(targetPkg.Module.Path))
	}
	if err := os.WriteFile(filepath.Join(bridgeDir, "go.mod"), []byte(modStmt), 0o644); err != nil {
		return "", "", "", fmt.Errorf("write stage go.mod: %w", err)
	}

	var workBuf strings.Builder
	workBuf.WriteString("go 1.27\n\nuse (\n\t./bridge\n")
	for _, r := range modRoots {
		fmt.Fprintf(&workBuf, "\t%s\n", strconv.Quote(filepath.ToSlash(r)))
	}
	workBuf.WriteString(")\n")
	workPath = filepath.Join(stage, "go.work")
	if err := os.WriteFile(workPath, []byte(workBuf.String()), 0o644); err != nil {
		return "", "", "", fmt.Errorf("write stage go.work: %w", err)
	}

	cleanupOnErr = false
	return stage, bridgeDir, workPath, nil
}

func compileBoundArchive(ctx context.Context, prefix, target, buildMode, outDir string, targetPkg *load.Package, modRoots []string) error {
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return fmt.Errorf("resolve output directory: %w", err)
	}
	goos, goarch := resolveBindTargetOSArch(target)
	includeJNI := buildMode == "c-shared" && (goos == "android" || target == "android")

	stage, bridgeDir, workPath, err := stageBridgeWorkspace(absOut, targetPkg, modRoots, includeJNI)
	if err != nil {
		return err
	}
	defer func() {
		_ = os.RemoveAll(stage)
	}()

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

func origGetenv(key string) string {
	val := ""
	for _, kv := range cfg.OrigEnv {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == key || (runtime.GOOS == "windows" && strings.EqualFold(k, key)) {
			val = v
		}
	}
	return val
}

func applyDefaultMobileBuildTarget(target, format string) {
	if format != "c-shared" && format != "c-archive" {
		return
	}
	goos, goarch := resolveBindTargetOSArch(target)
	cfg.Goos = goos
	cfg.Goarch = goarch
	cfg.BuildContext.GOOS = goos
	cfg.BuildContext.GOARCH = goarch
}

func resolveBindTargetOSArch(target string) (string, string) {
	goos := origGetenv("GOOS")
	goarch := origGetenv("GOARCH")
	switch target {
	case "android":
		if goos == "" {
			goos = "android"
		}
		if goarch == "" {
			goarch = "arm64"
		}
	case "ios":
		if goos == "" {
			goos = "ios"
		}
		if goarch == "" {
			goarch = "arm64"
		}
	}
	if goos == "" {
		goos = cmp.Or(cfg.Goos, runtime.GOOS)
	}
	if goarch == "" {
		goarch = cmp.Or(cfg.Goarch, runtime.GOARCH)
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

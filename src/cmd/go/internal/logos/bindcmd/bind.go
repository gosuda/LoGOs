// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package bindcmd implements "logos bind" for native, Android, and iOS targets.
package bindcmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"cmd/go/internal/base"
	"cmd/go/internal/cfg"
	"cmd/go/internal/gover"
	"cmd/internal/quoted"

	"golang.org/x/mod/modfile"
)

var CmdBind = &base.Command{
	UsageLine: "logos bind [-target android|ios|c|cpp|rust|python|nodejs] [-format fmt] [-mobile-profile none|app|extension] [-symbols dir] [-ios-privacy=true|false] [-ios-privacy-reasons spec] [-emit-go dir] [-prefix name] [-abi list] [-javapkg name] [-swiftmod name] [-classpath path] [-python-platform tag] [-o output] package",
	Short:     "generate native foreign-language bindings for a package",
	Long: `
Bind generates idiomatic Swift (iOS), Kotlin (Android), C11, C++20, Rust,
Python, or Node.js bindings for the exported API of one .lgo or .go library
package and packages the native libraries they call.

Parameters, fields, and results may be booleans, sized integers, int, uint,
float32, float64, strings, []byte, slices, maps with basic keys, exported
value structs (including unit structs), option types T?, .lgo closed unions,
and exported pointer handle types *T together with their exported methods.
A function or method returns at most one value besides an optional final
error, surfaced as LogosGoError in Swift and LogosGoException in Kotlin.
A leading context.Context generates a Swift async throws or Kotlin suspend
call wired to task or coroutine cancellation. A result of iter.Seq[V] or
iter.Seq2[V, error] generates a pull-backed Swift AsyncStream /
AsyncThrowingStream or Kotlin Flow.

The -target flag selects android, ios, c, cpp, rust, python, or nodejs.
When omitted, ios is inferred from an .xcframework output path or an iOS
-format, and android is used otherwise. -prefix selects the native symbol
prefix for non-mobile targets.

	-target android
		Generates Kotlin bindings and 16 KiB-aligned Android shared
		libraries. Supports -format aar (default, requires kotlinc)
		and -format jni-source.
	-target ios
		Generates Swift bindings and an iOS Swift package or xcframework.
		Supports -format swift-package (default) and -format xcframework.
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

The -format flag selects the output layout:
  aar            Android archive compiled with kotlinc (default for android)
  jni-source     jniLibs/<abi>/ and kotlin/ tree for Gradle projects
  xcframework    Apple .xcframework plus companion <Name>.swift (default for -o *.xcframework)
  swift-package  Self-contained Swift Package directory with Package.swift (default for ios)
  shared         Native shared library or Node.js addon (default for non-mobile targets)
  static         Native static library archive
  source         Native binding sources without a compiled library
  addon          Alias for shared with -target nodejs

The -mobile-profile flag configures Go runtime presets and native log/slog
forwarding on mobile targets (default app):
  app        Cap default GOMAXPROCS to 4, set default GOMEMLIMIT to 256 MiB,
             forward default log/slog output to Logcat / os_log, and register
             memory-pressure trimming
  extension  Cap default GOMAXPROCS to 2, set default GOMEMLIMIT to 24 MiB for
             App Extensions / background services, forward default log/slog,
             and register extension-safe memory-pressure trimming
  none       Disable automatic GOMAXPROCS/GOMEMLIMIT tuning, log/slog
             forwarding, and automatic memory-pressure observers

Mobile packaging, privacy, security, and ejection flags:
  -symbols dir
      Write unstripped native debug symbols to dir (native-debug-symbols.zip on
      Android; <slice>/lib<name>.a on iOS) and strip packaged Android .so files.
      Android -format=aar always writes <stem>-native-debug-symbols.zip beside
      -o when -symbols is omitted.
  -ios-privacy=true|false
      Control PrivacyInfo.xcprivacy generation on iOS targets (default true).
  -ios-privacy-reasons spec
      Override or suppress iOS Required Reason API declarations using
      Category=CODE1;CODE2,OtherCategory=none (for example,
      FileTimestamp=C617.1;DDA9.1,DiskSpace=none).
  -emit-go dir
      Eject a pure-Go copy of the main module and generated mobile FFI bridge +
      Kotlin/Swift bindings into dir (and dir/_logos_bind) compilable with
      upstream Go 1.27+. -o may be omitted when -emit-go is set.

Functions, methods, types, and struct fields annotated with //logos:sensitive
automatically zero transient FFI wire buffers across Go, C, JNI, Kotlin, and
Swift (using CoW-free NSMutableData buffers on iOS) immediately after each call.

The -abi flag is a comma-separated list of target slices:
  android: arm64-v8a, x86_64, armeabi-v7a, x86 (default arm64-v8a,x86_64)
  ios:     ios-arm64, ios-arm64-simulator, ios-x86_64-simulator (default all three)

The synthesized cgo bridge compiles in an isolated temporary workspace, so
[build] cgo = "forbid" in the bound module remains intact. Android libraries
align ELF load segments to 16 KiB; iOS packages emit a reachability-scoped
PrivacyInfo.xcprivacy manifest. -python-platform overrides the Python wheel
platform tag when cross-generating a Python package.

Each iOS binding embeds one Go runtime archive. Do not link two separately
generated iOS bindings into one app: their Go runtime symbols conflict. Put
APIs that must coexist in one app behind a single facade package and bind
that facade until combined multi-package builds are supported.
	`,
}

var (
	bindO                 = CmdBind.Flag.String("o", "", "")
	bindTarget            = CmdBind.Flag.String("target", "", "")
	bindFormat            = CmdBind.Flag.String("format", "", "")
	bindPrefix            = CmdBind.Flag.String("prefix", "", "")
	bindABI               = CmdBind.Flag.String("abi", "", "")
	bindJavaPkg           = CmdBind.Flag.String("javapkg", "", "")
	bindSwiftMod          = CmdBind.Flag.String("swiftmod", "", "")
	bindClasspath         = CmdBind.Flag.String("classpath", "", "")
	bindPythonPlatform    = CmdBind.Flag.String("python-platform", "", "")
	bindMobileProfile     = CmdBind.Flag.String("mobile-profile", "", "")
	bindSymbols           = CmdBind.Flag.String("symbols", "", "")
	bindIOSPrivacy        = CmdBind.Flag.Bool("ios-privacy", true, "")
	bindIOSPrivacyReasons = CmdBind.Flag.String("ios-privacy-reasons", "", "")
	bindEmitGo            = CmdBind.Flag.String("emit-go", "", "")
)

func Register(root *base.Command) {
	CmdBind.Run = runBind
	root.Commands = append(root.Commands, CmdBind)
}

type targetKind string

const (
	targetAndroid targetKind = "android"
	targetIOS     targetKind = "ios"
)

const androidPageSize = 16384

type sliceSpec struct {
	name      string
	goos      string
	goarch    string
	appleArch string
	simulator bool
}

var androidSlices = map[string]sliceSpec{
	"arm64-v8a":   {name: "arm64-v8a", goos: "android", goarch: "arm64"},
	"x86_64":      {name: "x86_64", goos: "android", goarch: "amd64"},
	"armeabi-v7a": {name: "armeabi-v7a", goos: "android", goarch: "arm"},
	"x86":         {name: "x86", goos: "android", goarch: "386"},
}

var iosSlices = map[string]sliceSpec{
	"ios-arm64":            {name: "ios-arm64", goos: "ios", goarch: "arm64", appleArch: "arm64"},
	"arm64":                {name: "ios-arm64", goos: "ios", goarch: "arm64", appleArch: "arm64"},
	"ios-arm64-simulator":  {name: "ios-arm64-simulator", goos: "ios", goarch: "arm64", appleArch: "arm64", simulator: true},
	"ios-x86_64-simulator": {name: "ios-x86_64-simulator", goos: "ios", goarch: "amd64", appleArch: "x86_64", simulator: true},
	"x86_64":               {name: "ios-x86_64-simulator", goos: "ios", goarch: "amd64", appleArch: "x86_64", simulator: true},
	"amd64":                {name: "ios-x86_64-simulator", goos: "ios", goarch: "amd64", appleArch: "x86_64", simulator: true},
}

type options struct {
	output            string
	target            string
	format            string
	abi               string
	javaPkg           string
	swiftMod          string
	classpath         string
	mobileProfile     string
	symbolsDir        string
	noIOSPrivacy      bool
	iosPrivacyReasons string
	emitGo            string
}

type config struct {
	output            string
	target            targetKind
	format            string
	slices            []sliceSpec
	javaPkg           string
	swiftMod          string
	classpath         string
	profile           mobileProfile
	symbolsDir        string
	noIOSPrivacy      bool
	iosPrivacyReasons string
	emitGo            string
}

type preparedPlan struct {
	cfg            *config
	library        string
	modulePath     string
	symPrefix      string
	javaPkg        string
	swiftMod       string
	cModule        string
	roots          []string
	bridge         []byte
	jniShim        []byte
	kotlin         []byte
	cHeader        []byte
	swift          []byte
	privacyReasons []privacyCategory
}

func runBind(ctx context.Context, cmd *base.Command, args []string) {
	if len(args) != 1 || (*bindO == "" && *bindEmitGo == "") {
		base.Fatalf("usage: %s", cmd.UsageLine)
	}
	if isNativeTarget(canonicalTarget(*bindTarget)) {
		if *bindO == "" {
			base.Fatalf("usage: %s", cmd.UsageLine)
		}
		if *bindMobileProfile != "" || *bindSymbols != "" || !*bindIOSPrivacy || *bindIOSPrivacyReasons != "" || *bindEmitGo != "" {
			base.Fatalf("logos bind: mobile runtime, privacy, symbol, and -emit-go flags are only supported for -target android or ios")
		}
		defer cleanupNormalizedOverlays()
		if err := initBindOverlay(); err != nil {
			base.Fatalf("logos bind: loading source overlay: %v", err)
		}
		output, err := filepath.Abs(*bindO)
		if err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		target := canonicalTarget(*bindTarget)
		format, err := checkNativeFlags(target, *bindFormat)
		if err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		if err := runNative(ctx, target, format, args[0], output); err != nil {
			base.Fatalf("logos bind: %v", err)
		}
		return
	}
	opts := options{
		output:            *bindO,
		target:            *bindTarget,
		format:            *bindFormat,
		abi:               *bindABI,
		javaPkg:           *bindJavaPkg,
		swiftMod:          *bindSwiftMod,
		classpath:         *bindClasspath,
		mobileProfile:     *bindMobileProfile,
		symbolsDir:        *bindSymbols,
		noIOSPrivacy:      !*bindIOSPrivacy,
		iosPrivacyReasons: *bindIOSPrivacyReasons,
		emitGo:            *bindEmitGo,
	}
	if err := executeBind(ctx, opts, args[0]); err != nil {
		base.Fatalf("logos bind: %v", err)
	}
}

func resolveConfig(opts options) (*config, error) {
	if opts.output == "" && opts.emitGo == "" {
		return nil, errors.New("missing -o output path")
	}
	var absOut string
	if opts.output != "" {
		var err error
		absOut, err = filepath.Abs(opts.output)
		if err != nil {
			return nil, err
		}
	}
	var absEmitGo string
	if opts.emitGo != "" {
		var err error
		absEmitGo, err = filepath.Abs(opts.emitGo)
		if err != nil {
			return nil, err
		}
	}
	var absSymbols string
	if opts.symbolsDir != "" {
		var err error
		absSymbols, err = filepath.Abs(opts.symbolsDir)
		if err != nil {
			return nil, err
		}
	}

	var target targetKind
	switch opts.target {
	case "":
		if opts.format == "xcframework" || opts.format == "swift-package" || strings.HasSuffix(strings.ToLower(absOut), ".xcframework") {
			target = targetIOS
		} else {
			target = targetAndroid
		}
	case "android":
		target = targetAndroid
	case "ios":
		target = targetIOS
	default:
		return nil, fmt.Errorf("unsupported target %q; expected android or ios", opts.target)
	}

	format := opts.format
	switch target {
	case targetAndroid:
		if format == "" {
			format = "aar"
		}
		if format != "aar" && format != "jni-source" {
			return nil, fmt.Errorf("unsupported format %q for target android; expected aar or jni-source", format)
		}
	case targetIOS:
		if format == "" {
			if strings.HasSuffix(strings.ToLower(absOut), ".xcframework") {
				format = "xcframework"
			} else {
				format = "swift-package"
			}
		}
		if format != "xcframework" && format != "swift-package" {
			return nil, fmt.Errorf("unsupported format %q for target ios; expected xcframework or swift-package", format)
		}
	}

	slicesList, err := parseSlices(target, opts.abi)
	if err != nil {
		return nil, err
	}
	if opts.javaPkg != "" && !validJavaPackage(opts.javaPkg) {
		return nil, fmt.Errorf("invalid Java package %q", opts.javaPkg)
	}
	if opts.swiftMod != "" && !validSwiftModule(opts.swiftMod) {
		return nil, fmt.Errorf("invalid Swift module name %q", opts.swiftMod)
	}
	profile, err := parseMobileProfile(opts.mobileProfile)
	if err != nil {
		return nil, err
	}
	if _, err := parseIOSPrivacyOverrides(opts.iosPrivacyReasons); err != nil {
		return nil, err
	}
	return &config{
		output:            absOut,
		target:            target,
		format:            format,
		slices:            slicesList,
		javaPkg:           opts.javaPkg,
		swiftMod:          opts.swiftMod,
		classpath:         opts.classpath,
		profile:           profile,
		symbolsDir:        absSymbols,
		noIOSPrivacy:      opts.noIOSPrivacy,
		iosPrivacyReasons: opts.iosPrivacyReasons,
		emitGo:            absEmitGo,
	}, nil
}

func parseSlices(target targetKind, raw string) ([]sliceSpec, error) {
	if raw == "" {
		if target == targetIOS {
			raw = "ios-arm64,ios-arm64-simulator,ios-x86_64-simulator"
		} else {
			raw = "arm64-v8a,x86_64"
		}
	}
	table := androidSlices
	if target == targetIOS {
		table = iosSlices
	}
	var out []sliceSpec
	seen := map[string]bool{}
	for item := range strings.SplitSeq(raw, ",") {
		item = strings.TrimSpace(item)
		spec, ok := table[item]
		if !ok {
			return nil, fmt.Errorf("unknown %s slice %q", target, item)
		}
		if seen[spec.name] {
			return nil, fmt.Errorf("duplicate %s slice %q", target, spec.name)
		}
		seen[spec.name] = true
		out = append(out, spec)
	}
	return out, nil
}

func executeBind(ctx context.Context, opts options, pattern string) error {
	c, err := resolveConfig(opts)
	if err != nil {
		return err
	}
	plan, err := preparePlan(ctx, c, pattern)
	if err != nil {
		return err
	}
	if c.emitGo != "" {
		if err := plan.emitPureGoWorkspace(ctx, c.emitGo); err != nil {
			return err
		}
	}
	if c.output == "" {
		return nil
	}

	work, err := os.MkdirTemp("", "logos-bind-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()

	packaged, unstripped, err := plan.buildWithSymbols(ctx, work)
	if err != nil {
		return err
	}
	switch c.format {
	case "jni-source":
		if err := plan.writeJNISources(c.output, packaged); err != nil {
			return err
		}
		if c.symbolsDir != "" {
			return plan.writeAndroidDebugSymbols(plan.androidSymbolsZipPath(), unstripped)
		}
		return nil
	case "aar":
		if err := plan.writeAAR(ctx, c.output, work, packaged); err != nil {
			return err
		}
		return plan.writeAndroidDebugSymbols(plan.androidSymbolsZipPath(), unstripped)
	case "xcframework":
		if err := plan.writeStandaloneXCFramework(c.output, work, packaged); err != nil {
			return err
		}
		return plan.writeIOSSymbols(unstripped)
	case "swift-package":
		if err := plan.writeSwiftPackage(c.output, work, packaged); err != nil {
			return err
		}
		return plan.writeIOSSymbols(unstripped)
	default:
		return fmt.Errorf("unhandled format %q", c.format)
	}
}

func preparePlan(ctx context.Context, c *config, pattern string) (*preparedPlan, error) {
	var first *preparedPlan
	privacyMap := map[string]privacyCategory{}
	for _, sl := range c.slices {
		loaded, err := loadSlice(ctx, pattern, sl)
		if err != nil {
			return nil, err
		}
		plan, err := compilePlan(c, loaded)
		if err != nil {
			return nil, err
		}
		for _, cat := range plan.privacyReasons {
			privacyMap[cat.apiType] = cat
		}
		if first == nil {
			first = plan
			continue
		}
		if !bytes.Equal(first.bridge, plan.bridge) || !bytes.Equal(first.kotlin, plan.kotlin) || !bytes.Equal(first.swift, plan.swift) {
			return nil, fmt.Errorf("the exported surface of %s differs between %s and %s", pattern, c.slices[0].name, sl.name)
		}
		for _, root := range plan.roots {
			if !slices.Contains(first.roots, root) {
				first.roots = append(first.roots, root)
			}
		}
	}
	var merged []privacyCategory
	for _, key := range slices.Sorted(maps.Keys(privacyMap)) {
		merged = append(merged, privacyMap[key])
	}
	resolved, err := resolveIOSPrivacyCategories(!c.noIOSPrivacy, c.iosPrivacyReasons, merged)
	if err != nil {
		return nil, err
	}
	first.privacyReasons = resolved
	return first, nil
}

func compilePlan(c *config, loaded *loadedPackage) (*preparedPlan, error) {
	schema, err := buildSchema(loaded)
	if err != nil {
		return nil, err
	}
	cleanName := sanitizeIdent(loaded.pkg.Name())
	sum := sha256.Sum256([]byte(loaded.importPath))
	symPrefix := "LogosBind_" + strings.ToLower(cleanName) + "_" + hex.EncodeToString(sum[:4])
	library := "logos" + strings.ToLower(cleanName)

	inferred := slices.Clone(loaded.privacy)
	if (schema.HasAsync || schema.HasStream) && !slices.ContainsFunc(inferred, func(cat privacyCategory) bool {
		return cat.apiType == privacyCatFileTimestamp
	}) {
		inferred = append(inferred, privacyCategory{
			apiType: privacyCatFileTimestamp,
			reason:  "C617.1",
		})
	}
	privacy, err := resolveIOSPrivacyCategories(c == nil || !c.noIOSPrivacy, func() string {
		if c == nil {
			return ""
		}
		return c.iosPrivacyReasons
	}(), inferred)
	if err != nil {
		return nil, err
	}
	plan := &preparedPlan{
		cfg:            c,
		library:        library,
		modulePath:     loaded.importPath,
		symPrefix:      symPrefix,
		roots:          slices.Clone(loaded.roots),
		privacyReasons: privacy,
	}
	profile := mobileProfileApp
	if c != nil && c.profile != "" {
		profile = c.profile
	}
	bridge, err := generateGoBridge(schema, symPrefix, profile)
	if err != nil {
		return nil, err
	}
	plan.bridge = bridge

	switch c.target {
	case targetAndroid:
		javaPkg := c.javaPkg
		if javaPkg == "" {
			javaPkg = "go." + sanitizeLowerIdent(loaded.pkg.Name())
		}
		plan.javaPkg = javaPkg
		plan.jniShim = generateJNIShim(javaPkg, symPrefix)
		plan.kotlin = generateKotlin(schema, javaPkg, library)
	case targetIOS:
		swiftMod := c.swiftMod
		if swiftMod == "" {
			swiftMod = upperFirst(cleanName)
		}
		cModule := "Logos" + swiftMod + "FFI"
		if swiftMod == cModule {
			cModule += "Core"
		}
		plan.swiftMod = swiftMod
		plan.cModule = cModule
		plan.cHeader = generateCHeader(cModule, symPrefix)
		plan.swift = generateSwift(schema, cModule, symPrefix, profile)
	}
	return plan, nil
}

func (p *preparedPlan) buildWithSymbols(ctx context.Context, work string) (packaged, unstripped map[string]string, err error) {
	bridgeDir := filepath.Join(work, "bridge")
	workFile := filepath.Join(work, "go.work")
	workData, err := workFileData(bridgeDir, p.roots)
	if err != nil {
		return nil, nil, err
	}
	err = errors.Join(
		writeFile(workFile, workData),
		writeFile(filepath.Join(bridgeDir, "go.mod"), fmt.Appendf(nil, "module %s/logosbindbridge\n\ngo %s\n", p.modulePath, gover.Local())),
		writeFile(filepath.Join(bridgeDir, "bridge.go"), p.bridge),
	)
	if err != nil {
		return nil, nil, err
	}
	if p.cfg.target == targetAndroid {
		if err := writeFile(filepath.Join(bridgeDir, "jni.c"), p.jniShim); err != nil {
			return nil, nil, err
		}
	}

	packaged = make(map[string]string, len(p.cfg.slices))
	unstripped = make(map[string]string, len(p.cfg.slices))
	stripAndroid := p.cfg.target == targetAndroid && (p.cfg.format == "aar" || p.cfg.symbolsDir != "")

	for _, sl := range p.cfg.slices {
		var rawOut string
		var buildArgs []string
		switch p.cfg.target {
		case targetAndroid:
			rawOut = filepath.Join(work, "unstripped", sl.name, "lib"+p.library+".so")
			ldflags := fmt.Sprintf("-ldflags=-extldflags=-Wl,-z,max-page-size=%d", androidPageSize)
			buildArgs = []string{"build", "-buildmode=c-shared", "-trimpath", "-buildvcs=false", ldflags, "-o", rawOut, "."}
		case targetIOS:
			rawOut = filepath.Join(work, "unstripped", sl.name, "lib"+p.library+".a")
			buildArgs = []string{"build", "-buildmode=c-archive", "-trimpath", "-buildvcs=false", "-o", rawOut, "."}
		}
		cmd, err := toolchain(ctx, sl, buildArgs...)
		if err != nil {
			return nil, nil, err
		}
		cmd.Dir = bridgeDir
		cmd.Env = append(cmd.Env, "GOWORK="+workFile)
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return nil, nil, fmt.Errorf("building %s: %w", sl.name, err)
		}
		if p.cfg.target == targetAndroid {
			if err := checkELFAlignment(rawOut); err != nil {
				return nil, nil, err
			}
		}
		unstripped[sl.name] = rawOut
		if stripAndroid {
			strippedOut := filepath.Join(work, "out", sl.name, "lib"+p.library+".so")
			if err := stripAndroidSharedLibrary(ctx, cmd.Env, rawOut, strippedOut); err != nil {
				return nil, nil, err
			}
			packaged[sl.name] = strippedOut
		} else {
			packaged[sl.name] = rawOut
		}
	}
	return packaged, unstripped, nil
}

var toolchainExe = os.Executable

func toolchain(ctx context.Context, sl sliceSpec, args ...string) (*exec.Cmd, error) {
	exe, err := toolchainExe()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Args[0] = "logos"
	env := cfg.SelfEnv(os.Environ())
	drops := append([]string{"GOFLAGS", "GOOS", "GOARCH", "CGO_ENABLED", "GOARM"}, unchangedCompilerEnv()...)
	env = withoutEnv(env, drops...)
	env = append(env,
		"GOFLAGS="+sourceSelectionGOFLAGS(),
		"GOOS="+sl.goos,
		"GOARCH="+sl.goarch,
		"CGO_ENABLED=1",
	)
	if sl.goarch == "arm" {
		env = append(env, "GOARM=7")
	}
	if sl.goos == "ios" && runtime.GOOS == "darwin" && !hasExplicitTargetCC(env, sl) {
		if iosEnv, ok := resolveDarwinIOSEnv(ctx, env, sl); ok {
			env = iosEnv
		}
	}
	cmd.Env = env
	return cmd, nil
}

func hasExplicitTargetCC(env []string, sl sliceSpec) bool {
	perTarget := "CC_FOR_" + sl.goos + "_" + sl.goarch
	for _, kv := range env {
		name, val, ok := strings.Cut(kv, "=")
		if !ok || val == "" {
			continue
		}
		if name == "CC" || name == "CC_FOR_TARGET" || name == perTarget {
			return true
		}
	}
	return false
}

func resolveDarwinIOSEnv(ctx context.Context, env []string, sl sliceSpec) ([]string, bool) {
	sdk := "iphoneos"
	triple := sl.appleArch + "-apple-ios15.0"
	if sl.simulator {
		sdk = "iphonesimulator"
		triple += "-simulator"
	}
	sdkOut, err := exec.CommandContext(ctx, "xcrun", "--sdk", sdk, "--show-sdk-path").Output()
	if err != nil {
		return nil, false
	}
	sdkPath := strings.TrimSpace(string(sdkOut))
	if info, err := os.Stat(sdkPath); err != nil || !info.IsDir() {
		return nil, false
	}
	clangOut, err := exec.CommandContext(ctx, "xcrun", "--sdk", sdk, "--find", "clang").Output()
	if err != nil {
		return nil, false
	}
	clangPath := strings.TrimSpace(string(clangOut))
	if clangPath == "" {
		return nil, false
	}
	ccQuoted, err := quoted.Join([]string{clangPath})
	if err != nil {
		return nil, false
	}
	flagQuoted, err := quoted.Join([]string{"-target", triple, "-isysroot", sdkPath})
	if err != nil {
		return nil, false
	}
	cflags := appendSpace(lookupEnv(env, "CGO_CFLAGS"), flagQuoted)
	ldflags := appendSpace(lookupEnv(env, "CGO_LDFLAGS"), flagQuoted)
	env = withoutEnv(env, "CC", "CGO_CFLAGS", "CGO_LDFLAGS")
	return append(env, "CC="+ccQuoted, "CGO_CFLAGS="+cflags, "CGO_LDFLAGS="+ldflags), true
}

func lookupEnv(env []string, key string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && k == key {
			return v
		}
	}
	return ""
}

func appendSpace(existing, extra string) string {
	if existing == "" {
		return extra
	}
	return existing + " " + extra
}

func withoutEnv(env []string, names ...string) []string {
	drop := make(map[string]bool, len(names))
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

func sourceSelectionGOFLAGS() string {
	return sourceSelectionFromGOFLAGS(base.GOFLAGS())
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

func writeFile(name string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o777); err != nil {
		return err
	}
	return os.WriteFile(name, data, 0o666)
}

func sanitizeIdent(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if s == "" {
		return "Pkg"
	}
	if unicode.IsDigit(rune(s[0])) {
		return "_" + s
	}
	return s
}

func sanitizeLowerIdent(raw string) string {
	return strings.ToLower(sanitizeIdent(raw))
}

func validJavaPackage(pkg string) bool {
	if pkg == "" {
		return false
	}
	for seg := range strings.SplitSeq(pkg, ".") {
		if !validASCIIIdent(seg) {
			return false
		}
	}
	return true
}

func validSwiftModule(name string) bool {
	return validASCIIIdent(name)
}

func validASCIIIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit {
			return false
		}
	}
	return true
}

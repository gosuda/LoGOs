// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"internal/testenv"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMobileProfileConfigAndCodegen(t *testing.T) {
	cDefault, err := resolveConfig(options{output: "build/app.aar"})
	if err != nil {
		t.Fatalf("resolveConfig(default): %v", err)
	}
	if cDefault.profile != mobileProfileApp {
		t.Fatalf("default profile = %q, want %q", cDefault.profile, mobileProfileApp)
	}
	for _, valid := range []mobileProfile{mobileProfileNone, mobileProfileApp, mobileProfileExtension} {
		c, err := resolveConfig(options{output: "build/app.aar", mobileProfile: string(valid)})
		if err != nil {
			t.Fatalf("resolveConfig(%q): %v", valid, err)
		}
		if c.profile != valid {
			t.Fatalf("profile = %q, want %q", c.profile, valid)
		}
	}
	if _, err := resolveConfig(options{output: "build/app.aar", mobileProfile: "widget"}); err == nil {
		t.Fatal("expected error for invalid -mobile-profile")
	}

	if testing.Short() {
		t.Skip("skipping mobile profile codegen compilation check in -short mode")
	}

	dir := t.TempDir()
	writeTestFiles(t, dir, map[string]string{
		"go.mod": "module example.com/extdemo\n\ngo 1.27\n",
		"ext.go": `package extdemo

func Ping(name string) string {
	return "pong:" + name
}
`,
	})

	withTestToolchain(t, dir)
	hostSlice := sliceSpec{name: "host", goos: runtime.GOOS, goarch: runtime.GOARCH}
	loaded, err := loadSlice(t.Context(), ".", hostSlice)
	if err != nil {
		t.Fatalf("loadSlice: %v", err)
	}

	// 1. Extension profile (24 MiB Jetsam-safe ceiling, maxProcs=2, extension-safe observer).
	extIOS, err := compilePlan(&config{
		output:  filepath.Join(dir, "ExtPkg"),
		target:  targetIOS,
		format:  "swift-package",
		slices:  []sliceSpec{hostSlice},
		profile: mobileProfileExtension,
	}, loaded)
	if err != nil {
		t.Fatalf("compilePlan(extension ios): %v", err)
	}
	bridgeExt := string(extIOS.bridge)
	for _, want := range []string{
		"_logosApplyMobileProfile(2, 25165824)",
		`_logosInstallDefaultSlog("Go/extdemo")`,
		"__android_log_write",
		"os_log_with_type",
		"case -7:\n\t\treturn _logosTrimMemory()",
	} {
		if !strings.Contains(bridgeExt, want) {
			t.Errorf("extension bridge missing %q:\n%s", want, bridgeExt)
		}
	}
	if strings.Contains(bridgeExt, `"fmt"`) || strings.Contains(bridgeExt, `"reflect"`) {
		t.Errorf("extension bridge unexpectedly imports fmt or reflect:\n%s", bridgeExt)
	}

	swExt := string(extIOS.swift)
	for _, want := range []string{
		"public enum LogosRuntime {",
		"public static func trimMemory()",
		"DispatchSource.makeMemoryPressureSource",
		"_ = _logosMemoryObserver",
	} {
		if !strings.Contains(swExt, want) {
			t.Errorf("extension Swift output missing %q:\n%s", want, swExt)
		}
	}
	if strings.Contains(swExt, "UIApplication") || strings.Contains(swExt, "import UIKit") {
		t.Errorf("Swift output must stay App-Extension-safe without UIApplication/UIKit:\n%s", swExt)
	}
	if extIOS.schemaAPI() != "Extdemo" {
		t.Fatalf("schemaAPI() = %q, want Extdemo", extIOS.schemaAPI())
	}

	// 2. Android Kotlin runtime controls.
	appAndroid, err := compilePlan(&config{
		output:  filepath.Join(dir, "app.aar"),
		target:  targetAndroid,
		format:  "aar",
		slices:  []sliceSpec{hostSlice},
		profile: mobileProfileApp,
	}, loaded)
	if err != nil {
		t.Fatalf("compilePlan(app android): %v", err)
	}
	if !strings.Contains(string(appAndroid.bridge), "_logosApplyMobileProfile(4, 268435456)") {
		t.Fatalf("app bridge missing 4 procs / 256 MiB preset:\n%s", appAndroid.bridge)
	}
	ktApp := string(appAndroid.kotlin)
	for _, want := range []string{
		"object LogosRuntime {",
		"fun trimMemory()",
		"fun onTrimMemory(level: Int)",
	} {
		if !strings.Contains(ktApp, want) {
			t.Errorf("Kotlin output missing %q:\n%s", want, ktApp)
		}
	}

	// 3. Profile "none" omits automatic init/observers while keeping manual trimMemory().
	noneIOS, err := compilePlan(&config{
		output:  filepath.Join(dir, "NonePkg"),
		target:  targetIOS,
		format:  "swift-package",
		slices:  []sliceSpec{hostSlice},
		profile: mobileProfileNone,
	}, loaded)
	if err != nil {
		t.Fatalf("compilePlan(none ios): %v", err)
	}
	if strings.Contains(string(noneIOS.bridge), "_logosApplyMobileProfile") || strings.Contains(string(noneIOS.bridge), "_logosInstallDefaultSlog") {
		t.Errorf("none profile bridge unexpectedly contains automatic runtime init:\n%s", noneIOS.bridge)
	}
	if !strings.Contains(string(noneIOS.bridge), "_logosTrimMemory()") {
		t.Errorf("none profile bridge missing _logosTrimMemory handler")
	}
	if strings.Contains(string(noneIOS.swift), "_logosMemoryObserver") {
		t.Errorf("none profile Swift output unexpectedly installs memory observer:\n%s", noneIOS.swift)
	}
	if !strings.Contains(string(noneIOS.swift), "public enum LogosRuntime") {
		t.Errorf("none profile Swift output missing LogosRuntime.trimMemory()")
	}
}

func TestMobileProfileLiveRuntimeAndSlogNonIntrusive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping live CGo mobile runtime profile test in -short mode")
	}
	testenv.MustHaveCGO(t)

	root := t.TempDir()
	// Package 1: uses default slog without overriding SetDefault.
	sdkDefault := filepath.Join(root, "sdkdefault")
	writeTestFiles(t, sdkDefault, map[string]string{
		"go.mod": "module example.com/sdkdefault\n\ngo 1.27\n",
		"sdk.go": `package sdkdefault

import "log/slog"

func EmitLogs() string {
	logger := slog.Default().With("app", "vault").WithGroup("net")
	logger.Info("sync completed", "seq", 42, "peer", "node a", slog.Group("tls", "v", "1.3", "ok", true))
	return "ok"
}
`,
	})

	// Package 2: installs its own custom slog default handler during package init().
	sdkCustom := filepath.Join(root, "sdkcustom")
	writeTestFiles(t, sdkCustom, map[string]string{
		"go.mod": "module example.com/sdkcustom\n\ngo 1.27\n",
		"sdk.go": `package sdkcustom

import (
	"bytes"
	"log/slog"
	"sync"
)

var (
	mu  sync.Mutex
	buf bytes.Buffer
)

func init() {
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	})))
}

func EmitAndRead() string {
	mu.Lock()
	defer mu.Unlock()
	buf.Reset()
	slog.Info("custom preserved", "k", 7)
	return buf.String()
}
`,
	})

	hostSlice := sliceSpec{name: "host", goos: runtime.GOOS, goarch: runtime.GOARCH}
	goTool := testenv.GoToolPath(t)

	// Verify Package 1: extension preset (maxProcs<=2, 24 MiB GOMEMLIMIT), op -7 trimMemory, and field-order-preserving slog.
	withTestToolchain(t, sdkDefault)
	loadedDef, err := loadSlice(t.Context(), ".", hostSlice)
	if err != nil {
		t.Fatalf("loadSlice(sdkdefault): %v", err)
	}
	planDef, err := compilePlan(&config{
		output:  filepath.Join(root, "DefPkg"),
		target:  targetIOS,
		format:  "swift-package",
		slices:  []sliceSpec{hostSlice},
		profile: mobileProfileExtension,
	}, loadedDef)
	if err != nil {
		t.Fatalf("compilePlan(sdkdefault): %v", err)
	}

	bridgeDef := filepath.Join(root, "bridgedef")
	workDef, err := workFileData(bridgeDef, planDef.roots)
	if err != nil {
		t.Fatalf("workFileData(def): %v", err)
	}
	workDefPath := filepath.Join(root, "def.work")
	if err := os.WriteFile(workDefPath, workDef, 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFiles(t, bridgeDef, map[string]string{
		"go.mod":    "module example.com/sdkdefault/logosbindbridge\n\ngo 1.27\n",
		"bridge.go": string(planDef.bridge),
		"c_abi.go": fmt.Sprintf(`package main

/*
#include <stdint.h>
extern void *%[1]s_Call(int32_t op, int64_t token, void *inPtr, int32_t inLen, int32_t *outLen);
extern void %[1]s_Free(void *ptr);
static void *call_abi(int32_t op) {
	int32_t n = 0;
	void *p = %[1]s_Call(op, 0, 0, 0, &n);
	return p;
}
static void free_abi(void *p) { %[1]s_Free(p); }
*/
import "C"

func callZeroArgABI(op int32) {
	p := C.call_abi(C.int32_t(op))
	C.free_abi(p)
}
`, planDef.symPrefix),
		"profile_test.go": `package main

import (
	"log/slog"
	"runtime"
	"runtime/debug"
	"testing"
)

func TestExtensionPresetAndOrderedSlog(t *testing.T) {
	if procs := runtime.GOMAXPROCS(0); procs > 2 {
		t.Fatalf("GOMAXPROCS = %d, want <= 2 under extension profile", procs)
	}
	if lim := debug.SetMemoryLimit(-1); lim != 24<<20 {
		t.Fatalf("GOMEMLIMIT = %d, want %d (24 MiB)", lim, int64(24<<20))
	}

	var gotTag, gotLine string
	var gotLevel slog.Level
	_logosNativeLogHook = func(level slog.Level, tag, msg string) {
		gotLevel = level
		gotTag = tag
		gotLine = msg
	}
	defer func() { _logosNativeLogHook = nil }()

	callZeroArgABI(0)  // EmitLogs
	callZeroArgABI(-7) // _logosTrimMemory

	if gotLevel != slog.LevelInfo {
		t.Fatalf("slog level = %v, want INFO", gotLevel)
	}
	if gotTag != "Go/sdkdefault" {
		t.Fatalf("slog tag = %q, want Go/sdkdefault", gotTag)
	}
	wantLine := "sync completed app=vault net.seq=42 net.peer=\"node a\" net.tls.v=1.3 net.tls.ok=true"
	if gotLine != wantLine {
		t.Fatalf("slog formatted line =\n got: %q\nwant: %q", gotLine, wantLine)
	}
}
`,
	})

	cmdDef := exec.CommandContext(t.Context(), goTool, "test", "-race", "-count=1", ".")
	cmdDef.Args[0] = "logos"
	cmdDef.Dir = bridgeDef
	cmdDef.Env = append(withoutEnv(os.Environ(), "GOMAXPROCS", "GOMEMLIMIT"),
		"GOWORK="+workDefPath,
		"CGO_ENABLED=1",
		"GOPROXY=off",
		"GOTOOLCHAIN=local",
		"GOENV=off",
	)
	if out, err := cmdDef.CombinedOutput(); err != nil {
		t.Fatalf("default slog & extension profile live test failed: %v\n%s", err, out)
	}

	// Verify Package 2: custom slog.SetDefault installed by bound package init() is NOT overwritten.
	withTestToolchain(t, sdkCustom)
	loadedCust, err := loadSlice(t.Context(), ".", hostSlice)
	if err != nil {
		t.Fatalf("loadSlice(sdkcustom): %v", err)
	}
	planCust, err := compilePlan(&config{
		output:  filepath.Join(root, "CustPkg"),
		target:  targetAndroid,
		format:  "aar",
		slices:  []sliceSpec{hostSlice},
		profile: mobileProfileApp,
	}, loadedCust)
	if err != nil {
		t.Fatalf("compilePlan(sdkcustom): %v", err)
	}

	bridgeCust := filepath.Join(root, "bridgecust")
	workCust, err := workFileData(bridgeCust, planCust.roots)
	if err != nil {
		t.Fatalf("workFileData(cust): %v", err)
	}
	workCustPath := filepath.Join(root, "cust.work")
	if err := os.WriteFile(workCustPath, workCust, 0o644); err != nil {
		t.Fatal(err)
	}
	writeTestFiles(t, bridgeCust, map[string]string{
		"go.mod":    "module example.com/sdkcustom/logosbindbridge\n\ngo 1.27\n",
		"bridge.go": string(planCust.bridge),
		"custom_test.go": `package main

import (
	"log/slog"
	"strings"
	"testing"
)

func TestCustomSlogHandlerPreserved(t *testing.T) {
	hookCalled := false
	_logosNativeLogHook = func(_ slog.Level, _, _ string) {
		hookCalled = true
	}
	defer func() { _logosNativeLogHook = nil }()

	reply := _logosHandle(0, 0, &_logosReader{})
	r := &_logosReader{b: reply}
	if tag := r.get(1); tag != 0 {
		t.Fatalf("unexpected error tag %d", tag)
	}
	got := string(r.take(r.count()))
	if hookCalled {
		t.Fatal("mobile slog bridge overwrote custom user slog.SetDefault handler")
	}
	if !strings.Contains(got, "msg=\"custom preserved\"") || !strings.Contains(got, "k=7") {
		t.Fatalf("custom handler output = %q, want custom TextHandler record", got)
	}
}
`,
	})

	cmdCust := exec.CommandContext(t.Context(), goTool, "test", "-race", "-count=1", ".")
	cmdCust.Args[0] = "logos"
	cmdCust.Dir = bridgeCust
	cmdCust.Env = append(withoutEnv(os.Environ(), "GOMAXPROCS", "GOMEMLIMIT"),
		"GOWORK="+workCustPath,
		"CGO_ENABLED=1",
		"GOPROXY=off",
		"GOTOOLCHAIN=local",
		"GOENV=off",
	)
	if out, err := cmdCust.CombinedOutput(); err != nil {
		t.Fatalf("custom slog preservation test failed: %v\n%s", err, out)
	}
}

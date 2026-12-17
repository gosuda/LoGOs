// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"cmp"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"cmd/internal/quoted"
)

// minimumAndroidAPI is the minimum Android API level supported by modern
// 64-bit NDK LLVM toolchains (Android 5.0 Lollipop, API 21).
const minimumAndroidAPI = 21

var mobileHostOS = runtime.GOOS

var mobileXcrun = func(args ...string) (string, error) {
	out, err := exec.Command("xcrun", args...).Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// mobileCompiler resolves an Android NDK or Apple Xcode SDK C/C++ compiler
// when targeting GOOS=android or GOOS=ios without an explicit user CC/CXX.
// Returning "" falls back to the caller's existing PATH / zig resolution.
func mobileCompiler(goos, goarch, kind string) string {
	switch goos {
	case "android":
		return androidNDKCompiler(goarch, kind)
	case "ios":
		return iosXcrunCompiler(goarch, kind)
	default:
		return ""
	}
}

func androidNDKCompiler(goarch, kind string) string {
	prefix, ok := androidNDKTriplePrefix(goarch)
	if !ok {
		return ""
	}
	suffix := "-clang"
	if kind == "c++" {
		suffix = "-clang++"
	}
	requestedAPI := os.Getenv("ANDROID_API")
	for _, ndk := range []string{os.Getenv("ANDROID_NDK_HOME"), os.Getenv("ANDROID_NDK_ROOT")} {
		if ndk == "" {
			continue
		}
		binDir := androidNDKBinDir(ndk)
		if binDir == "" {
			continue
		}
		if exe := findAndroidClangWrapper(binDir, prefix, suffix, requestedAPI); exe != "" {
			return quoteSingleCommand(exe)
		}
	}
	return ""
}

func androidNDKTriplePrefix(goarch string) (string, bool) {
	switch goarch {
	case "arm64":
		return "aarch64-linux-android", true
	case "arm":
		return "armv7a-linux-androideabi", true
	case "amd64":
		return "x86_64-linux-android", true
	case "386":
		return "i686-linux-android", true
	default:
		return "", false
	}
}

func androidNDKHostTags(hostOS, hostArch string) []string {
	switch hostOS {
	case "linux":
		if hostArch == "arm64" {
			return []string{"linux-aarch64", "linux-arm64", "linux-x86_64"}
		}
		return []string{"linux-x86_64"}
	case "darwin":
		// Modern Android NDK bundles ship universal macOS binaries under darwin-x86_64.
		if hostArch == "arm64" {
			return []string{"darwin-arm64", "darwin-x86_64"}
		}
		return []string{"darwin-x86_64"}
	case "windows":
		return []string{"windows-x86_64"}
	default:
		return []string{hostOS + "-" + hostArch}
	}
}

// AndroidNDKBinDir returns the LLVM prebuilt bin directory of the configured
// ANDROID_NDK_HOME or ANDROID_NDK_ROOT toolchain, or "" when unavailable.
func AndroidNDKBinDir() string {
	for _, ndk := range []string{os.Getenv("ANDROID_NDK_HOME"), os.Getenv("ANDROID_NDK_ROOT")} {
		if ndk == "" {
			continue
		}
		if binDir := androidNDKBinDir(ndk); binDir != "" {
			return binDir
		}
	}
	return ""
}

func androidNDKBinDir(ndk string) string {
	prebuilt := filepath.Join(ndk, "toolchains", "llvm", "prebuilt")
	for _, tag := range androidNDKHostTags(runtime.GOOS, runtime.GOARCH) {
		cand := filepath.Join(prebuilt, tag, "bin")
		if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
			return cand
		}
	}
	entries, err := os.ReadDir(prebuilt)
	if err != nil {
		return ""
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for _, name := range names {
		cand := filepath.Join(prebuilt, name, "bin")
		if fi, err := os.Stat(cand); err == nil && fi.IsDir() {
			return cand
		}
	}
	return ""
}

func findAndroidClangWrapper(binDir, prefix, suffix, requestedAPI string) string {
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{".cmd", ".exe", ""}
	}
	if requestedAPI != "" {
		api, err := strconv.Atoi(requestedAPI)
		if err != nil || api < minimumAndroidAPI {
			return ""
		}
		for _, ext := range exts {
			cand := filepath.Join(binDir, prefix+strconv.Itoa(api)+suffix+ext)
			if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
				return cand
			}
		}
		return ""
	}
	entries, err := os.ReadDir(binDir)
	if err != nil {
		return ""
	}
	bestAPI := 0
	bestPath := ""
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		rest := name[len(prefix):]
		for _, ext := range exts {
			tail := suffix + ext
			if !strings.HasSuffix(rest, tail) {
				continue
			}
			digits := rest[:len(rest)-len(tail)]
			api, err := strconv.Atoi(digits)
			if err != nil || api < minimumAndroidAPI {
				continue
			}
			if bestPath == "" || api < bestAPI {
				bestAPI = api
				bestPath = filepath.Join(binDir, name)
			}
			break
		}
	}
	return bestPath
}

func iosXcrunCompiler(goarch, kind string) string {
	if mobileHostOS != "darwin" {
		return ""
	}
	var arch, defaultSDK string
	switch goarch {
	case "arm64":
		arch = "arm64"
		defaultSDK = "iphoneos"
	case "amd64":
		arch = "x86_64"
		defaultSDK = "iphonesimulator"
	default:
		return ""
	}
	sdk := cmp.Or(os.Getenv("LOGOS_IOS_SDK"), defaultSDK)
	tool := "clang"
	if kind == "c++" {
		tool = "clang++"
	}
	ccOut, err := mobileXcrun("--sdk", sdk, "--find", tool)
	if err != nil {
		return ""
	}
	ccPath := strings.TrimSpace(ccOut)
	if ccPath == "" {
		return ""
	}
	sdkOut, err := mobileXcrun("--sdk", sdk, "--show-sdk-path")
	if err != nil {
		return ""
	}
	sdkPath := strings.TrimSpace(sdkOut)
	if sdkPath == "" {
		return ""
	}
	joined, err := quoted.Join([]string{ccPath, "-isysroot", sdkPath, "-arch", arch})
	if err != nil {
		return ""
	}
	return joined
}

func quoteSingleCommand(exe string) string {
	if !strings.ContainsAny(exe, " \t\"") {
		return exe
	}
	joined, err := quoted.Join([]string{exe})
	if err != nil {
		return exe
	}
	return joined
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package cfg

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeExecutable(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o777); err != nil {
		t.Fatal(err)
	}
}

func ndkWrapperName(prefixAndAPI, suffix string) string {
	if runtime.GOOS == "windows" {
		return prefixAndAPI + suffix + ".cmd"
	}
	return prefixAndAPI + suffix
}

func TestMobileCompilerAndroidNDK(t *testing.T) {
	ndk := filepath.Join(t.TempDir(), "Android NDK")
	hostTag := androidNDKHostTags(runtime.GOOS, runtime.GOARCH)[0]
	binDir := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", hostTag, "bin")

	// Boundary check around minimum Android API 21: API 20 must be ignored,
	// API 21 selected over API 24 by default, and ANDROID_API=24 honored.
	writeExecutable(t, filepath.Join(binDir, ndkWrapperName("aarch64-linux-android20", "-clang")))
	want21 := filepath.Join(binDir, ndkWrapperName("aarch64-linux-android21", "-clang"))
	want24 := filepath.Join(binDir, ndkWrapperName("aarch64-linux-android24", "-clang"))
	wantCXX21 := filepath.Join(binDir, ndkWrapperName("aarch64-linux-android21", "-clang++"))
	wantX8664 := filepath.Join(binDir, ndkWrapperName("x86_64-linux-android22", "-clang"))
	wantARM := filepath.Join(binDir, ndkWrapperName("armv7a-linux-androideabi21", "-clang"))
	want386 := filepath.Join(binDir, ndkWrapperName("i686-linux-android21", "-clang"))
	for _, p := range []string{want21, want24, wantCXX21, wantX8664, wantARM, want386} {
		writeExecutable(t, p)
	}

	t.Setenv("ANDROID_NDK_HOME", ndk)
	t.Setenv("ANDROID_NDK_ROOT", "")
	t.Setenv("ANDROID_API", "")

	cases := []struct {
		name   string
		goarch string
		kind   string
		api    string
		want   string
	}{
		{"arm64 picks lowest api>=21", "arm64", "cc", "", want21},
		{"arm64 c++ wrapper", "arm64", "c++", "", wantCXX21},
		{"arm64 honors ANDROID_API=24", "arm64", "cc", "24", want24},
		{"arm64 rejects ANDROID_API=20 below floor", "arm64", "cc", "20", ""},
		{"arm64 missing requested ANDROID_API=99", "arm64", "cc", "99", ""},
		{"amd64 wrapper", "amd64", "cc", "", wantX8664},
		{"arm wrapper", "arm", "cc", "", wantARM},
		{"386 wrapper", "386", "cc", "", want386},
		{"unsupported arch", "riscv64", "cc", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ANDROID_API", tc.api)
			got := mobileCompiler("android", tc.goarch, tc.kind)
			if tc.want == "" {
				if got != "" {
					t.Fatalf("mobileCompiler(android, %s, %s) = %q, want empty", tc.goarch, tc.kind, got)
				}
				return
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("mobileCompiler(android, %s, %s) = %q, want path %q", tc.goarch, tc.kind, got, tc.want)
			}
		})
	}

	t.Run("falls back to ANDROID_NDK_ROOT", func(t *testing.T) {
		t.Setenv("ANDROID_NDK_HOME", "")
		t.Setenv("ANDROID_NDK_ROOT", ndk)
		t.Setenv("ANDROID_API", "")
		got := mobileCompiler("android", "arm64", "cc")
		if !strings.Contains(got, want21) {
			t.Fatalf("ANDROID_NDK_ROOT fallback = %q, want %q", got, want21)
		}
	})

	t.Run("falls back to ANDROID_NDK_ROOT when ANDROID_NDK_HOME is broken", func(t *testing.T) {
		t.Setenv("ANDROID_NDK_HOME", filepath.Join(t.TempDir(), "missing-ndk"))
		t.Setenv("ANDROID_NDK_ROOT", ndk)
		t.Setenv("ANDROID_API", "")
		got := mobileCompiler("android", "arm64", "cc")
		if !strings.Contains(got, want21) {
			t.Fatalf("broken ANDROID_NDK_HOME fallback = %q, want %q", got, want21)
		}
	})
}

func TestMobileCompilerIOSXcrun(t *testing.T) {
	origOS := mobileHostOS
	origXcrun := mobileXcrun
	t.Cleanup(func() {
		mobileHostOS = origOS
		mobileXcrun = origXcrun
	})

	mobileHostOS = "darwin"
	mobileXcrun = func(args ...string) (string, error) {
		joined := strings.Join(args, " ")
		switch joined {
		case "--sdk iphoneos --find clang":
			return "/Applications/Xcode.app/Toolchains/usr/bin/clang\n", nil
		case "--sdk iphoneos --find clang++":
			return "/Applications/Xcode.app/Toolchains/usr/bin/clang++\n", nil
		case "--sdk iphoneos --show-sdk-path":
			return "/Applications/Xcode.app/Platforms/iPhoneOS.platform/SDKs/iPhoneOS.sdk\n", nil
		case "--sdk iphonesimulator --find clang":
			return "/Applications/Xcode.app/Toolchains/usr/bin/clang\n", nil
		case "--sdk iphonesimulator --show-sdk-path":
			return "/Applications/Xcode.app/Platforms/iPhoneSimulator.platform/SDKs/iPhoneSimulator.sdk\n", nil
		default:
			return "", errors.New("xcrun failed")
		}
	}

	t.Setenv("LOGOS_IOS_SDK", "")
	gotDevice := mobileCompiler("ios", "arm64", "cc")
	wantDevice := "/Applications/Xcode.app/Toolchains/usr/bin/clang -isysroot /Applications/Xcode.app/Platforms/iPhoneOS.platform/SDKs/iPhoneOS.sdk -arch arm64"
	if gotDevice != wantDevice {
		t.Fatalf("ios/arm64 cc = %q, want %q", gotDevice, wantDevice)
	}

	gotCXX := mobileCompiler("ios", "arm64", "c++")
	if !strings.Contains(gotCXX, "clang++") || !strings.Contains(gotCXX, "-arch arm64") {
		t.Fatalf("ios/arm64 c++ = %q, want clang++ with -arch arm64", gotCXX)
	}

	gotSimX64 := mobileCompiler("ios", "amd64", "cc")
	if !strings.Contains(gotSimX64, "iPhoneSimulator.sdk") || !strings.Contains(gotSimX64, "-arch x86_64") {
		t.Fatalf("ios/amd64 cc = %q, want iphonesimulator x86_64", gotSimX64)
	}

	t.Setenv("LOGOS_IOS_SDK", "iphonesimulator")
	gotSimArm := mobileCompiler("ios", "arm64", "cc")
	if !strings.Contains(gotSimArm, "iPhoneSimulator.sdk") || !strings.Contains(gotSimArm, "-arch arm64") {
		t.Fatalf("ios/arm64 simulator override = %q, want iphonesimulator arm64", gotSimArm)
	}

	mobileHostOS = "linux"
	if got := mobileCompiler("ios", "arm64", "cc"); got != "" {
		t.Fatalf("non-darwin ios resolution = %q, want empty", got)
	}
}

func TestZigCompilerRespectsExplicitStartupCCOverMobile(t *testing.T) {
	origCgo := BuildContext.CgoEnabled
	origGoos, origGoarch := Goos, Goarch
	t.Cleanup(func() {
		BuildContext.CgoEnabled = origCgo
		Goos, Goarch = origGoos, origGoarch
	})

	ndk := t.TempDir()
	hostTag := androidNDKHostTags(runtime.GOOS, runtime.GOARCH)[0]
	binDir := filepath.Join(ndk, "toolchains", "llvm", "prebuilt", hostTag, "bin")
	ndkClang := filepath.Join(binDir, ndkWrapperName("aarch64-linux-android21", "-clang"))
	writeExecutable(t, ndkClang)
	t.Setenv("ANDROID_NDK_HOME", ndk)
	t.Setenv("ANDROID_API", "")

	BuildContext.CgoEnabled = true
	Goos, Goarch = "android", "arm64"

	if got := zigCompiler("custom-cc", "custom-cc", "cc"); got != "custom-cc" {
		t.Fatalf("explicit startup CC overridden: got %q, want custom-cc", got)
	}
	if got := zigCompiler("gcc", "", "cc"); !strings.Contains(got, ndkClang) {
		t.Fatalf("unset startup CC did not pick NDK clang: got %q, want %q", got, ndkClang)
	}
}

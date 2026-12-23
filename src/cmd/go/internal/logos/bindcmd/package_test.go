// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveConfig(t *testing.T) {
	c1, err := resolveConfig(options{output: "build/app.aar"})
	if err != nil {
		t.Fatalf("resolveConfig(default android): %v", err)
	}
	if c1.target != targetAndroid || c1.format != "aar" || len(c1.slices) != 2 {
		t.Fatalf("default android = %+v", c1)
	}

	c2, err := resolveConfig(options{output: "build/Vault.xcframework"})
	if err != nil {
		t.Fatalf("resolveConfig(.xcframework): %v", err)
	}
	if c2.target != targetIOS || c2.format != "xcframework" || len(c2.slices) != 3 {
		t.Fatalf(".xcframework inference = %+v", c2)
	}

	c3, err := resolveConfig(options{output: "build/VaultPkg", target: "ios"})
	if err != nil {
		t.Fatalf("resolveConfig(-target ios): %v", err)
	}
	if c3.target != targetIOS || c3.format != "swift-package" || len(c3.slices) != 3 {
		t.Fatalf("-target ios default = %+v", c3)
	}

	c4, err := resolveConfig(options{output: "build/VaultPkg", format: "swift-package", abi: "arm64, x86_64"})
	if err != nil {
		t.Fatalf("resolveConfig(swift-package): %v", err)
	}
	if c4.target != targetIOS || len(c4.slices) != 2 || c4.slices[0].name != "ios-arm64" || c4.slices[1].name != "ios-x86_64-simulator" {
		t.Fatalf("swift-package slices = %+v", c4.slices)
	}

	badCases := []options{
		{},
		{output: "out", target: "web"},
		{output: "out", target: "android", format: "xcframework"},
		{output: "out", target: "ios", format: "aar"},
		{output: "out", target: "android", abi: "mips64"},
		{output: "out", target: "ios", abi: "arm64,ios-arm64"},
		{output: "out", target: "android", javaPkg: "123.bad"},
		{output: "out", target: "ios", swiftMod: "Bad-Name"},
	}
	for i, tc := range badCases {
		if _, err := resolveConfig(tc); err == nil {
			t.Errorf("case %d (%+v): expected error, got nil", i, tc)
		}
	}
}

func TestSourceSelectionFromGOFLAGS(t *testing.T) {
	got := sourceSelectionFromGOFLAGS([]string{"-race", "-tags", "mobile,prod", "-v", "--tags=extra", "-mod=vendor"})
	if !strings.Contains(got, "-tags") || !strings.Contains(got, "mobile,prod") || !strings.Contains(got, "--tags=extra") {
		t.Fatalf("sourceSelectionFromGOFLAGS = %q, missing tags", got)
	}
	if strings.Contains(got, "-race") || strings.Contains(got, "-mod=vendor") {
		t.Fatalf("sourceSelectionFromGOFLAGS = %q, leaked non-tag flags", got)
	}
	if empty := sourceSelectionFromGOFLAGS([]string{"-race", "-v"}); empty != "" {
		t.Fatalf("expected empty GOFLAGS, got %q", empty)
	}
}

func TestWorkFileDataPreservesExistingWorkspace(t *testing.T) {
	root := t.TempDir()
	modA := filepath.Join(root, "modA")
	localDep := filepath.Join(root, "deps", "local")
	bridge := filepath.Join(root, "tmp", "bridge")
	workPath := filepath.Join(root, "go.work")

	rawWork := "go 1.25\n\nuse ./modA\n\nreplace example.com/dep => ./deps/local\n"
	if err := os.WriteFile(workPath, []byte(rawWork), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOWORK", workPath)

	out, err := workFileData(bridge, []string{modA})
	if err != nil {
		t.Fatalf("workFileData: %v", err)
	}
	text := string(out)
	for _, want := range []string{
		filepath.ToSlash(bridge),
		filepath.ToSlash(modA),
		filepath.ToSlash(localDep),
	} {
		if !strings.Contains(filepath.ToSlash(text), want) {
			t.Errorf("generated go.work missing %q:\n%s", want, text)
		}
	}
}

func TestRemoveStaleJNILibraries(t *testing.T) {
	out := t.TempDir()
	writeTestFiles(t, out, map[string]string{
		"jniLibs/arm64-v8a/liblogosdemo.so":   "old-arm64",
		"jniLibs/armeabi-v7a/liblogosdemo.so": "stale-armv7",
		"jniLibs/x86/liblogosdemo.so":         "stale-x86",
		"jniLibs/x86/libthirdparty.so":        "keep-thirdparty",
	})
	srcArm64 := filepath.Join(t.TempDir(), "liblogosdemo.so")
	if err := os.WriteFile(srcArm64, []byte("new-arm64"), 0o644); err != nil {
		t.Fatal(err)
	}

	plan := &preparedPlan{
		library: "logosdemo",
		javaPkg: "go.demo",
		kotlin:  []byte("package go.demo\n"),
	}
	if err := plan.writeJNISources(out, map[string]string{"arm64-v8a": srcArm64}); err != nil {
		t.Fatalf("writeJNISources: %v", err)
	}

	if _, err := os.Stat(filepath.Join(out, "jniLibs", "armeabi-v7a")); !os.IsNotExist(err) {
		t.Fatalf("expected empty stale ABI dir armeabi-v7a to be removed, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "jniLibs", "x86", "liblogosdemo.so")); !os.IsNotExist(err) {
		t.Fatalf("expected stale x86 liblogosdemo.so to be removed, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "jniLibs", "x86", "libthirdparty.so")); err != nil {
		t.Fatalf("expected third-party library to remain intact: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(out, "jniLibs", "arm64-v8a", "liblogosdemo.so")); err != nil || string(got) != "new-arm64" {
		t.Fatalf("updated arm64-v8a library = (%q, %v)", got, err)
	}
}

func makeMinimalELF64(align uint64) []byte {
	const (
		ehdrSize = 64
		phdrSize = 56
	)
	buf := make([]byte, ehdrSize+phdrSize)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[elf.EI_CLASS] = byte(elf.ELFCLASS64)
	buf[elf.EI_DATA] = byte(elf.ELFDATA2LSB)
	buf[elf.EI_VERSION] = byte(elf.EV_CURRENT)
	binary.LittleEndian.PutUint16(buf[16:18], uint16(elf.ET_DYN))
	binary.LittleEndian.PutUint16(buf[18:20], uint16(elf.EM_AARCH64))
	binary.LittleEndian.PutUint32(buf[20:24], uint32(elf.EV_CURRENT))
	binary.LittleEndian.PutUint64(buf[32:40], ehdrSize) // e_phoff
	binary.LittleEndian.PutUint16(buf[52:54], ehdrSize) // e_ehsize
	binary.LittleEndian.PutUint16(buf[54:56], phdrSize) // e_phentsize
	binary.LittleEndian.PutUint16(buf[56:58], 1)        // e_phnum

	ph := buf[ehdrSize:]
	binary.LittleEndian.PutUint32(ph[0:4], uint32(elf.PT_LOAD))
	binary.LittleEndian.PutUint32(ph[4:8], uint32(elf.PF_R|elf.PF_X))
	binary.LittleEndian.PutUint64(ph[48:56], align) // p_align
	return buf
}

func TestCheckELFAlignment(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "lib4k.so")
	good := filepath.Join(dir, "lib16k.so")
	if err := os.WriteFile(bad, makeMinimalELF64(4096), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, makeMinimalELF64(16384), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkELFAlignment(bad); err == nil || !strings.Contains(err.Error(), "ELF PT_LOAD alignment") {
		t.Fatalf("checkELFAlignment(4k) = %v, want alignment failure", err)
	}
	if err := checkELFAlignment(good); err != nil {
		t.Fatalf("checkELFAlignment(16k) = %v, want nil", err)
	}
}

func TestMachOFatArchiveAndIOSPackaging(t *testing.T) {
	work := t.TempDir()
	devLib := filepath.Join(work, "dev.a")
	simArmLib := filepath.Join(work, "sim-arm64.a")
	simX64Lib := filepath.Join(work, "sim-x86_64.a")
	for path, payload := range map[string]string{
		devLib:    "!<arch>\ndevice-arm64",
		simArmLib: "!<arch>\nsimulator-arm64",
		simX64Lib: "!<arch>\nsimulator-x86_64-payload",
	} {
		if err := os.WriteFile(path, []byte(payload), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cfgIOS := &config{
		target: targetIOS,
		slices: []sliceSpec{
			iosSlices["ios-arm64"],
			iosSlices["ios-arm64-simulator"],
			iosSlices["ios-x86_64-simulator"],
		},
	}
	plan := &preparedPlan{
		cfg:      cfgIOS,
		library:  "logosvault",
		swiftMod: "VaultKit",
		cModule:  "LogosVaultKitFFI",
		cHeader:  generateCHeader("LogosVaultKitFFI", "LogosBind_vault_deadbeef"),
		swift:    []byte("// swift bindings\n"),
		privacyReasons: []privacyCategory{
			{apiType: "NSPrivacyAccessedAPICategorySystemBootTime", reason: "35F9.1"},
		},
	}
	built := map[string]string{
		"ios-arm64":            devLib,
		"ios-arm64-simulator":  simArmLib,
		"ios-x86_64-simulator": simX64Lib,
	}

	// 1. Swift Package layout.
	spmOut := filepath.Join(t.TempDir(), "VaultPkg")
	if err := plan.writeSwiftPackage(spmOut, work, built); err != nil {
		t.Fatalf("writeSwiftPackage: %v", err)
	}

	pkgSwift, err := os.ReadFile(filepath.Join(spmOut, "Package.swift"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`name: "VaultKit"`, `.binaryTarget(name: "LogosVaultKitFFI", path: "LogosVaultKitFFI.xcframework")`, `.copy("PrivacyInfo.xcprivacy")`} {
		if !strings.Contains(string(pkgSwift), want) {
			t.Errorf("Package.swift missing %q:\n%s", want, pkgSwift)
		}
	}

	plist, err := os.ReadFile(filepath.Join(spmOut, "LogosVaultKitFFI.xcframework", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ios-arm64", "ios-arm64_x86_64-simulator", "<string>simulator</string>", "<string>XFWK</string>"} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist missing %q:\n%s", want, plist)
		}
	}

	privacy, err := os.ReadFile(filepath.Join(spmOut, "Sources", "VaultKit", "PrivacyInfo.xcprivacy"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(privacy), "NSPrivacyAccessedAPICategorySystemBootTime") || !strings.Contains(string(privacy), "35F9.1") {
		t.Fatalf("PrivacyInfo.xcprivacy missing boot time declaration:\n%s", privacy)
	}

	// Inspect the universal simulator fat archive binary header and slice offsets.
	fatBytes, err := os.ReadFile(filepath.Join(spmOut, "LogosVaultKitFFI.xcframework", "ios-arm64_x86_64-simulator", "liblogosvault.a"))
	if err != nil {
		t.Fatal(err)
	}
	if magic := binary.BigEndian.Uint32(fatBytes[0:4]); magic != machoFatMagic {
		t.Fatalf("fat magic = %#x, want %#x", magic, machoFatMagic)
	}
	if nArch := binary.BigEndian.Uint32(fatBytes[4:8]); nArch != 2 {
		t.Fatalf("nfat_arch = %d, want 2", nArch)
	}
	// Entry 0 must be sorted by cputype: x86_64 (0x01000007) before arm64 (0x0100000c).
	cpu0 := binary.BigEndian.Uint32(fatBytes[8:12])
	off0 := binary.BigEndian.Uint32(fatBytes[16:20])
	size0 := binary.BigEndian.Uint32(fatBytes[20:24])
	align0 := binary.BigEndian.Uint32(fatBytes[24:28])
	cpu1 := binary.BigEndian.Uint32(fatBytes[28:32])
	off1 := binary.BigEndian.Uint32(fatBytes[36:40])
	size1 := binary.BigEndian.Uint32(fatBytes[40:44])
	align1 := binary.BigEndian.Uint32(fatBytes[44:48])

	if cpu0 != machoCPUX86_64 || cpu1 != machoCPUARM64 {
		t.Fatalf("fat arch order = (%#x, %#x), want (%#x, %#x)", cpu0, cpu1, machoCPUX86_64, machoCPUARM64)
	}
	if align0 != machoFatAlign || align1 != machoFatAlign || off0%machoSliceAlign != 0 || off1%machoSliceAlign != 0 {
		t.Fatalf("fat alignment invalid: off0=%#x align0=%d off1=%#x align1=%d", off0, align0, off1, align1)
	}
	if !bytes.Equal(fatBytes[off0:off0+size0], []byte("!<arch>\nsimulator-x86_64-payload")) {
		t.Fatalf("slice 0 payload mismatch: %q", fatBytes[off0:off0+size0])
	}
	if !bytes.Equal(fatBytes[off1:off1+size1], []byte("!<arch>\nsimulator-arm64")) {
		t.Fatalf("slice 1 payload mismatch: %q", fatBytes[off1:off1+size1])
	}

	// 2. Standalone .xcframework + companion .swift layout.
	xcBase := filepath.Join(t.TempDir(), "VaultKit.xcframework")
	if err := plan.writeStandaloneXCFramework(xcBase, work, built); err != nil {
		t.Fatalf("writeStandaloneXCFramework: %v", err)
	}
	if _, err := os.Stat(filepath.Join(xcBase, "Info.plist")); err != nil {
		t.Fatalf("missing standalone Info.plist: %v", err)
	}
	if _, err := os.Stat(strings.TrimSuffix(xcBase, ".xcframework") + ".swift"); err != nil {
		t.Fatalf("missing companion Swift source: %v", err)
	}
}

func TestSwiftOutputPreflightRefusesUnownedPaths(t *testing.T) {
	work := t.TempDir()
	devLib := filepath.Join(work, "dev.a")
	if err := os.WriteFile(devLib, []byte("!<arch>\ndevice-arm64"), 0o644); err != nil {
		t.Fatal(err)
	}

	plan := &preparedPlan{
		cfg: &config{
			target: targetIOS,
			slices: []sliceSpec{iosSlices["ios-arm64"]},
		},
		library:  "logosvault",
		swiftMod: "VaultKit",
		cModule:  "LogosVaultKitFFI",
		cHeader:  generateCHeader("LogosVaultKitFFI", "LogosBind_vault_deadbeef"),
		swift:    []byte("// Code generated by logos bind. DO NOT EDIT.\n// swift bindings\n"),
		privacyReasons: []privacyCategory{
			{apiType: "NSPrivacyAccessedAPICategorySystemBootTime", reason: "35F9.1"},
		},
	}
	built := map[string]string{"ios-arm64": devLib}

	t.Run("SwiftPackageRefusesHandWrittenPackageSwift", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "VaultPkg")
		if err := os.MkdirAll(out, 0o755); err != nil {
			t.Fatal(err)
		}
		handWritten := "// swift-tools-version:5.9\n// hand written package manifest\nimport PackageDescription\nlet package = Package(name: \"HandWritten\")\n"
		pkgPath := filepath.Join(out, "Package.swift")
		if err := os.WriteFile(pkgPath, []byte(handWritten), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := plan.writeSwiftPackage(out, work, built); err == nil {
			t.Fatalf("writeSwiftPackage into output containing hand-written Package.swift succeeded, want error")
		}
		got, err := os.ReadFile(pkgPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != handWritten {
			t.Fatalf("hand-written Package.swift was modified:\ngot  %q\nwant %q", got, handWritten)
		}
		if _, err := os.Stat(filepath.Join(out, "LogosVaultKitFFI.xcframework")); !os.IsNotExist(err) {
			t.Fatalf("xcframework was created despite refusal, stat err = %v", err)
		}
	})

	t.Run("StandaloneXCFrameworkRefusesUnrelatedFile", func(t *testing.T) {
		xcBase := filepath.Join(t.TempDir(), "VaultKit.xcframework")
		if err := os.MkdirAll(xcBase, 0o755); err != nil {
			t.Fatal(err)
		}
		unrelated := "unrelated hand-placed file\n"
		unrelatedPath := filepath.Join(xcBase, "notes.txt")
		if err := os.WriteFile(unrelatedPath, []byte(unrelated), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := plan.writeStandaloneXCFramework(xcBase, work, built); err == nil {
			t.Fatalf("writeStandaloneXCFramework into xcframework containing an unrelated file succeeded, want error")
		}
		got, err := os.ReadFile(unrelatedPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != unrelated {
			t.Fatalf("unrelated file was modified:\ngot  %q\nwant %q", got, unrelated)
		}
	})

	t.Run("StandaloneXCFrameworkRefusesHandWrittenCompanionSwift", func(t *testing.T) {
		xcBase := filepath.Join(t.TempDir(), "VaultKit.xcframework")
		companion := strings.TrimSuffix(xcBase, ".xcframework") + ".swift"
		handWritten := "// hand written companion source\nlet handWritten = true\n"
		if err := os.WriteFile(companion, []byte(handWritten), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := plan.writeStandaloneXCFramework(xcBase, work, built); err == nil {
			t.Fatalf("writeStandaloneXCFramework beside hand-written companion .swift succeeded, want error")
		}
		got, err := os.ReadFile(companion)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != handWritten {
			t.Fatalf("hand-written companion .swift was modified:\ngot  %q\nwant %q", got, handWritten)
		}
	})

	freshOut := filepath.Join(t.TempDir(), "FreshPkg")
	if err := plan.writeSwiftPackage(freshOut, work, built); err != nil {
		t.Fatalf("writeSwiftPackage to fresh output: %v", err)
	}
	if err := plan.writeSwiftPackage(freshOut, work, built); err != nil {
		t.Fatalf("second writeSwiftPackage to generated output: %v", err)
	}
}

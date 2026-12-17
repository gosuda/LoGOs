// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"archive/zip"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cmd/go/internal/load"
	"cmd/go/internal/modinfo"
	"cmd/internal/logos/bindir"
)

func sampleWalletSchema(ejected bool) *bindir.Schema {
	u32 := bindir.TypeRef{Kind: bindir.KindUint, Bits: 32}
	str := bindir.TypeRef{Kind: bindir.KindString}
	i64 := bindir.TypeRef{Kind: bindir.KindInt, Bits: 64}
	reqRef := bindir.TypeRef{Kind: bindir.KindStruct, Name: "SignRequest"}
	return &bindir.Schema{
		PackageName:  "wallet",
		ImportPath:   "example.com/wallet",
		LogosPackage: !ejected,
		Structs: []bindir.StructDecl{
			{
				Name: "Approved",
				Fields: []bindir.FieldDecl{
					{Name: "Signature", Type: bindir.TypeRef{Kind: bindir.KindBytes}},
				},
				Sensitive: true,
			},
			{
				Name: "Rejected",
				Fields: []bindir.FieldDecl{
					{Name: "Reason", Type: str},
				},
			},
			{
				Name: "SignRequest",
				Fields: []bindir.FieldDecl{
					{Name: "KeyID", Type: str},
					{Name: "Path", Type: bindir.TypeRef{Kind: bindir.KindSlice, Elem: &u32}},
					{Name: "Memo", Type: bindir.TypeRef{Kind: bindir.KindOption, Elem: &str, Bare: false}},
				},
			},
		},
		Unions: []bindir.UnionDecl{
			{
				Name: "Outcome",
				Variants: []bindir.UnionVariant{
					{Name: "Approved", Type: bindir.TypeRef{Kind: bindir.KindStruct, Name: "Approved"}},
					{Name: "Rejected", Type: bindir.TypeRef{Kind: bindir.KindStruct, Name: "Rejected"}},
				},
			},
		},
		Handles: []bindir.HandleDecl{
			{
				Name: "Signer",
				Methods: []bindir.FuncDecl{
					{
						Name:       "Sign",
						HasContext: true,
						Sensitive:  true,
						Params: []bindir.ParamDecl{
							{Name: "req", Type: bindir.TypeRef{Kind: bindir.KindNonNilPtr, Elem: &reqRef}},
						},
						Results:  []bindir.TypeRef{{Kind: bindir.KindUnion, Name: "Outcome"}},
						HasError: true,
					},
					{
						Name:       "Watch",
						HasContext: true,
						Params: []bindir.ParamDecl{
							{Name: "topic", Type: str},
						},
						Stream: &bindir.StreamDecl{
							Item:     str,
							HasError: true,
						},
					},
				},
			},
		},
		Functions: []bindir.FuncDecl{
			{
				Name:      "NewSigner",
				Sensitive: true,
				Params: []bindir.ParamDecl{
					{Name: "seed", Type: bindir.TypeRef{Kind: bindir.KindBytes}},
				},
				Results:  []bindir.TypeRef{{Kind: bindir.KindHandle, Name: "Signer", Nullable: false}},
				HasError: true,
			},
			{
				Name: "VerifyDigest",
				Params: []bindir.ParamDecl{
					{
						Name:           "payload",
						Type:           bindir.TypeRef{Kind: bindir.KindBytes},
						ConstViewBytes: true,
						ZeroCopy:       true,
					},
				},
				Results: []bindir.TypeRef{{Kind: bindir.KindBool}},
			},
			{
				Name: "SplitHostPort",
				Params: []bindir.ParamDecl{
					{Name: "addr", Type: str},
					{Name: "tags", Type: bindir.TypeRef{Kind: bindir.KindMap, Key: &str, Elem: &i64}},
				},
				Results:  []bindir.TypeRef{str, {Kind: bindir.KindInt, Bits: 32}},
				HasError: true,
			},
		},
	}
}

func TestGenerateGoBridgeSwiftAndKotlin(t *testing.T) {
	schema := sampleWalletSchema(false)

	bridge, err := GenerateGoBridge(schema, GoBridgeOptions{
		Prefix:        "Wallet",
		Ejected:       false,
		MobileProfile: bindir.ProfileExtension,
	})
	if err != nil {
		t.Fatalf("GenerateGoBridge: %v", err)
	}
	fset := token.NewFileSet()
	for name, src := range map[string][]byte{
		"wire.go":                bridge.WireGo,
		"bridge_cgo.go":          bridge.BridgeCgoGo,
		"handle_cgo.go":          bridge.HandleCgoGo,
		"handle_nocgo.go":        bridge.HandlePure,
		"mobile_slog_android.go": bridge.MobileSlogAndroid,
		"mobile_slog_darwin.go":  bridge.MobileSlogDarwin,
	} {
		if _, err := parser.ParseFile(fset, name, src, parser.AllErrors); err != nil {
			t.Fatalf("generated %s failed Go parse: %v\n%s", name, err, string(src))
		}
	}
	wireStr := string(bridge.WireGo)
	for _, needle := range []string{
		`"logos/rt"`,
		`debug.SetMemoryLimit(24 << 20)`,
		`debug.SetGCPercent(50)`,
		`func _dispatch_Wallet_TrimMemory()`,
		`func _newTask() uint64`,
		`func _cancelTask(id uint64)`,
		`iter.Pull2(_seq)`,
		`r.readBytesBorrowed()`,
		`defer clear(in)`,
	} {
		if !strings.Contains(wireStr, needle) {
			t.Errorf("wire.go missing %q:\n%s", needle, wireStr)
		}
	}
	cgoStr := string(bridge.BridgeCgoGo)
	if !strings.Contains(cgoStr, "_borrowInputView(inPtr, inLen)") {
		t.Errorf("bridge_cgo.go missing zero-copy _borrowInputView:\n%s", cgoStr)
	}
	hdrStr := string(bridge.CHeader)
	for _, needle := range []string{
		"void Wallet_Free(uint8_t *ptr, size_t n);",
		"void Wallet_TrimMemory(void);",
		"uint64_t Wallet_NewTask(void);",
		"void Wallet_CancelTask(uint64_t id);",
		"int32_t Wallet_StreamClose(uint64_t handle, uint8_t **outPtr, size_t *outLen);",
		"int32_t Wallet_StreamNext_Method_Signer_Watch(uint64_t handle, uint8_t **outPtr, size_t *outLen);",
	} {
		if !strings.Contains(hdrStr, needle) {
			t.Errorf("header missing %q:\n%s", needle, hdrStr)
		}
	}

	ejectedBridge, err := GenerateGoBridge(schema, GoBridgeOptions{
		Prefix:        "Wallet",
		Ejected:       true,
		MobileProfile: bindir.ProfileNone,
	})
	if err != nil {
		t.Fatalf("GenerateGoBridge(ejected): %v", err)
	}
	if !strings.Contains(string(ejectedBridge.WireGo), `"github.com/gosuda/loGos/rt"`) {
		t.Fatalf("expected ejected support module import in ejected wire.go:\n%s", string(ejectedBridge.WireGo))
	}
	if strings.Contains(string(ejectedBridge.WireGo), "_applyLogosMobileProfile") {
		t.Fatalf("ProfileNone should omit _applyLogosMobileProfile:\n%s", string(ejectedBridge.WireGo))
	}

	sw, err := GenerateSwift(schema, "Wallet", bindir.ProfileExtension)
	if err != nil {
		t.Fatalf("GenerateSwift: %v", err)
	}
	swiftCode := string(sw.SwiftSource)
	for _, needle := range []string{
		"public struct SignRequest: Equatable, Sendable",
		"public var memo: String?",
		"public enum Outcome: Equatable, Sendable",
		"case approved(Approved)",
		"case rejected(Rejected)",
		"public final class Signer: @unchecked Sendable",
		"public static func trimMemory()",
		"public static func newSigner(seed: Data) throws -> Signer",
		"public func sign(req: SignRequest) async throws -> Outcome",
		"withTaskCancellationHandler",
		"Wallet_CancelTask(_taskID)",
		"public func watch(topic: String) -> AsyncThrowingStream<String, Error>",
		"defer { _zeroLogosBytes(&",
		"!Bundle.main.bundlePath.hasSuffix(\".appex\")",
		"public struct SplitHostPortResult: Sendable",
	} {
		if !strings.Contains(swiftCode, needle) {
			t.Errorf("Swift output missing %q:\n%s", needle, swiftCode)
		}
	}

	kt, err := GenerateKotlin(schema, "Wallet")
	if err != nil {
		t.Fatalf("GenerateKotlin: %v", err)
	}
	kotlinCode := string(kt.KotlinSource)
	for _, needle := range []string{
		"package example.com.wallet",
		"data class SignRequest(",
		"val memo: String?",
		"sealed interface Outcome",
		"data class Approved(val value: example.com.wallet.Approved)",
		"internal fun Outcome._encode(w: _LogosWireWriter)",
		"class WalletCancelToken",
		"class WalletStream<T>",
		"class Signer internal constructor(private var _handle: ULong) : AutoCloseable",
		"fun trimMemory()",
		"fun onTrimMemory(level: Int)",
		"fun newSigner(seed: ByteArray): Signer",
		"suspend fun sign(req: SignRequest, cancelToken: WalletCancelToken? = null): Outcome",
		"fun watch(topic: String, cancelToken: WalletCancelToken? = null): WalletStream<String>",
		"reqBytes.fill(0)",
		"data class SplitHostPortResult(val r0: String, val r1: Int)",
	} {
		if !strings.Contains(kotlinCode, needle) {
			t.Errorf("Kotlin output missing %q:\n%s", needle, kotlinCode)
		}
	}
	jniStr := string(kt.JNICSource)
	for _, needle := range []string{
		"JNIEXPORT jbyteArray JNICALL Java_example_com_wallet_WalletJni_nativeWalletFnNewSigner",
		"JNIEXPORT jlong JNICALL Java_example_com_wallet_WalletJni_nativeWalletNewTask",
		"JNIEXPORT void JNICALL Java_example_com_wallet_WalletJni_nativeWalletCancelTask",
		"JNIEXPORT void JNICALL Java_example_com_wallet_WalletJni_nativeWalletTrimMemory",
		"struct JNINativeInterface_",
	} {
		if !strings.Contains(jniStr, needle) {
			t.Errorf("JNI C output missing %q:\n%s", needle, jniStr)
		}
	}
}

func TestEmitBindTreePrivacyAndPackaging(t *testing.T) {
	if err := validateBindFlags(&bindFlags{target: "bad", format: "source", outDir: "x"}); err == nil {
		t.Fatal("expected error for invalid -target")
	}
	if err := validateBindFlags(&bindFlags{target: "all", format: "bad", outDir: "x"}); err == nil {
		t.Fatal("expected error for invalid -format")
	}
	if err := validateBindFlags(&bindFlags{target: "all", format: "source", mobileProfile: "bad", outDir: "x"}); err == nil {
		t.Fatal("expected error for invalid -mobile-profile")
	}
	if err := validateBindFlags(&bindFlags{target: "ios", format: "aar", outDir: "x"}); err == nil {
		t.Fatal("expected error for -target=ios -format=aar")
	}
	if err := validateBindFlags(&bindFlags{target: "android", format: "xcframework", outDir: "x"}); err == nil {
		t.Fatal("expected error for -target=android -format=xcframework")
	}
	if err := validateBindFlags(&bindFlags{target: "all", format: "source"}); err == nil {
		t.Fatal("expected error when both -o and --emit-go are empty")
	}

	// Verify reachability-driven iOS PrivacyInfo.xcprivacy generation.
	minPrivacy, err := DetectIOSPrivacyFromImports([]string{"crypto/sha256", "math"}, "")
	if err != nil {
		t.Fatalf("DetectIOSPrivacyFromImports(minimal): %v", err)
	}
	if len(minPrivacy) != 1 || minPrivacy[0].Category != PrivacyCatSystemBootTime {
		t.Fatalf("minimal privacy = %+v, want only SystemBootTime", minPrivacy)
	}
	osPrivacy, err := DetectIOSPrivacyFromImports([]string{"os"}, "UserDefaults=CA92.1")
	if err != nil {
		t.Fatalf("DetectIOSPrivacyFromImports(os+override): %v", err)
	}
	privacyXML := RenderIOSPrivacyManifest(osPrivacy)
	for _, needle := range []string{
		PrivacyCatSystemBootTime,
		"35F9.1",
		PrivacyCatFileTimestamp,
		"C617.1",
		PrivacyCatUserDefaults,
		"CA92.1",
	} {
		if !strings.Contains(string(privacyXML), needle) {
			t.Errorf("PrivacyInfo.xcprivacy missing %q:\n%s", needle, string(privacyXML))
		}
	}

	outDir := filepath.Join(t.TempDir(), "out")
	schema := sampleWalletSchema(false)
	err = emitBindTree(schema, nil, emitTreeOptions{
		Prefix:        "Wallet",
		Target:        "all",
		OutDir:        outDir,
		MobileProfile: bindir.ProfileApp,
		PrivacyXML:    privacyXML,
	})
	if err != nil {
		t.Fatalf("emitBindTree: %v", err)
	}
	// Re-running emitBindTree on a non-empty -o directory must be refused.
	if err := emitBindTree(schema, nil, emitTreeOptions{
		Prefix: "Wallet",
		Target: "all",
		OutDir: outDir,
	}); err == nil {
		t.Fatal("expected non-empty output directory to be refused")
	}
	if err := EmitJNISourceSupport(outDir, "Wallet", "example.com.wallet"); err != nil {
		t.Fatalf("EmitJNISourceSupport: %v", err)
	}

	expectedFiles := []string{
		filepath.Join(outDir, "go", "wire.go"),
		filepath.Join(outDir, "go", "bridge_cgo.go"),
		filepath.Join(outDir, "go", "mobile_slog_android.go"),
		filepath.Join(outDir, "go", "mobile_slog_darwin.go"),
		filepath.Join(outDir, "include", "CWallet.h"),
		filepath.Join(outDir, "ios", "Wallet.swift"),
		filepath.Join(outDir, "ios", "PrivacyInfo.xcprivacy"),
		filepath.Join(outDir, "ios", "CWalletLogosBind", "module.modulemap"),
		filepath.Join(outDir, "android", "kotlin", "example", "com", "wallet", "Wallet.kt"),
		filepath.Join(outDir, "android", "jni", "wallet_logos_bind_jni.c"),
		filepath.Join(outDir, "android", "jni", "CMakeLists.txt"),
		filepath.Join(outDir, "android", "proguard-rules.pro"),
	}
	for _, f := range expectedFiles {
		if fi, err := os.Stat(f); err != nil || fi.Size() == 0 {
			t.Errorf("expected non-empty generated file %s (err=%v)", f, err)
		}
	}

	// Verify XCFramework + SwiftPM assembly.
	fakeArchive := filepath.Join(outDir, "fake_libwallet.a")
	if err := os.WriteFile(fakeArchive, []byte("!<arch>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	xcfDir := filepath.Join(outDir, "WalletLogosBind.xcframework")
	err = AssembleXCFrameworkBundle(xcfDir, []XCFrameworkSlice{
		{
			Identifier:     "ios-arm64",
			LibraryName:    "libwallet_logos_bind.a",
			ArchivePath:    fakeArchive,
			HeadersDir:     filepath.Join(outDir, "ios", "CWalletLogosBind"),
			Platform:       "ios",
			Architectures:  []string{"arm64"},
			PrivacyXMLData: privacyXML,
		},
		{
			Identifier:     "ios-arm64_x86_64-simulator",
			LibraryName:    "libwallet_logos_bind.a",
			ArchivePath:    fakeArchive,
			HeadersDir:     filepath.Join(outDir, "ios", "CWalletLogosBind"),
			Platform:       "ios",
			Variant:        "simulator",
			Architectures:  []string{"arm64", "x86_64"},
			PrivacyXMLData: privacyXML,
		},
	})
	if err != nil {
		t.Fatalf("AssembleXCFrameworkBundle: %v", err)
	}
	if err := writeSwiftPackageTree(outDir, "Wallet"); err != nil {
		t.Fatalf("writeSwiftPackageTree: %v", err)
	}
	for _, f := range []string{
		filepath.Join(xcfDir, "Info.plist"),
		filepath.Join(xcfDir, "ios-arm64", "libwallet_logos_bind.a"),
		filepath.Join(xcfDir, "ios-arm64", "Headers", "CWallet.h"),
		filepath.Join(xcfDir, "ios-arm64", "PrivacyInfo.xcprivacy"),
		filepath.Join(outDir, "Package.swift"),
		filepath.Join(outDir, "Sources", "Wallet", "Wallet.swift"),
	} {
		if fi, err := os.Stat(f); err != nil || fi.Size() == 0 {
			t.Errorf("expected non-empty xcframework/SPM file %s (err=%v)", f, err)
		}
	}

	// Verify AAR + native-debug-symbols.zip assembly.
	aarPath := filepath.Join(outDir, "wallet_logos_bind.aar")
	symZipPath := filepath.Join(outDir, "native-debug-symbols.zip")
	abiMap := map[string][]byte{
		"arm64-v8a": []byte("\x7fELF-arm64"),
		"x86_64":    []byte("\x7fELF-x86_64"),
	}
	if err := AssembleAARArchive(aarPath, "example.com.wallet", "libwallet_logos_bind.so", abiMap, nil); err != nil {
		t.Fatalf("AssembleAARArchive: %v", err)
	}
	if err := WriteAndroidDebugSymbolsZip(symZipPath, "libwallet_logos_bind.so", abiMap); err != nil {
		t.Fatalf("WriteAndroidDebugSymbolsZip: %v", err)
	}
	assertZipEntries(t, aarPath, []string{
		"AndroidManifest.xml",
		"R.txt",
		"classes.jar",
		"jni/arm64-v8a/libwallet_logos_bind.so",
		"jni/x86_64/libwallet_logos_bind.so",
		"proguard.txt",
	})
	assertZipEntries(t, symZipPath, []string{
		"arm64-v8a/libwallet_logos_bind.so",
		"x86_64/libwallet_logos_bind.so",
	})
}

func TestEdgeCasesCollisionsRecursionMapsAndModVersions(t *testing.T) {
	str := bindir.TypeRef{Kind: bindir.KindString}
	optStr := bindir.TypeRef{Kind: bindir.KindOption, Elem: &str, Bare: true, GoPtr: true}
	innerMap := bindir.TypeRef{Kind: bindir.KindMap, Key: &str, Elem: &optStr}
	outerMap := bindir.TypeRef{Kind: bindir.KindMap, Key: &str, Elem: &innerMap}
	nodeRef := bindir.TypeRef{Kind: bindir.KindStruct, Name: "Node"}
	optNode := bindir.TypeRef{Kind: bindir.KindOption, Elem: &nodeRef, Bare: true, GoPtr: true}

	schema := &bindir.Schema{
		PackageName: "client",
		ImportPath:  "example.com/sdk/v2/client",
		Structs: []bindir.StructDecl{
			{
				Name: "Node",
				Fields: []bindir.FieldDecl{
					{Name: "Label", Type: str},
					{Name: "Next", Type: optNode},
				},
			},
		},
		Handles: []bindir.HandleDecl{
			{Name: "Client"},
		},
		Functions: []bindir.FuncDecl{
			{
				Name: "NewClient",
				Params: []bindir.ParamDecl{
					{Name: "nested", Type: outerMap},
					{Name: "root", Type: nodeRef},
				},
				Results: []bindir.TypeRef{{Kind: bindir.KindHandle, Name: "Client"}},
			},
		},
	}

	sw, err := GenerateSwift(schema, "Client", bindir.ProfileApp)
	if err != nil {
		t.Fatalf("GenerateSwift(edge): %v", err)
	}
	swiftStr := string(sw.SwiftSource)
	for _, needle := range []string{
		"public enum ClientFunctions {",
		"private var _box_next: [Node]",
		"public var next: Node?",
		"for _k_p0 in _m_p0.keys.sorted()",
		"for _k_p0_mv in _m_p0_mv.keys.sorted()",
	} {
		if !strings.Contains(swiftStr, needle) {
			t.Errorf("Swift edge output missing %q:\n%s", needle, swiftStr)
		}
	}

	kt, err := GenerateKotlin(schema, "Client")
	if err != nil {
		t.Fatalf("GenerateKotlin(edge): %v", err)
	}
	ktStr := string(kt.KotlinSource)
	for _, needle := range []string{
		"object ClientFunctions {",
		"for (_k_p0 in _m_p0.keys.sorted())",
		"for (_k_p0_mv in _m_p0_mv.keys.sorted())",
		"val _opt_p0_mv_mv = _v_p0_mv",
	} {
		if !strings.Contains(ktStr, needle) {
			t.Errorf("Kotlin edge output missing %q:\n%s", needle, ktStr)
		}
	}

	modDir := t.TempDir()
	goDir := filepath.Join(t.TempDir(), "out", "go")
	pkg := &load.Package{
		PackagePublic: load.PackagePublic{
			ImportPath: "example.com/sdk/v2/client",
			Module: &modinfo.ModulePublic{
				Path: "example.com/sdk/v2",
				Dir:  modDir,
			},
		},
	}
	goMod := string(renderSourceBridgeGoMod(goDir, schema, pkg))
	if !strings.Contains(goMod, "require example.com/sdk/v2 v2.0.0") {
		t.Fatalf("expected v2.0.0 module requirement in go.mod:\n%s", goMod)
	}
	if !strings.Contains(goMod, "replace example.com/sdk/v2 =>") {
		t.Fatalf("expected local replace directive in go.mod:\n%s", goMod)
	}
}

func assertZipEntries(t *testing.T, zipPath string, want []string) {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer func() {
		_ = zr.Close()
	}()
	have := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		have[f.Name] = true
	}
	for _, w := range want {
		if !have[w] {
			t.Errorf("zip %s missing entry %q (have %v)", zipPath, w, have)
		}
	}
}

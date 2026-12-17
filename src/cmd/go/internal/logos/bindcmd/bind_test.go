// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
						Name: "Sign",
						Params: []bindir.ParamDecl{
							{Name: "req", Type: bindir.TypeRef{Kind: bindir.KindNonNilPtr, Elem: &reqRef}},
						},
						Results:  []bindir.TypeRef{{Kind: bindir.KindUnion, Name: "Outcome"}},
						HasError: true,
					},
				},
			},
		},
		Functions: []bindir.FuncDecl{
			{
				Name: "NewSigner",
				Params: []bindir.ParamDecl{
					{Name: "seed", Type: bindir.TypeRef{Kind: bindir.KindBytes}},
				},
				Results:  []bindir.TypeRef{{Kind: bindir.KindHandle, Name: "Signer", Nullable: false}},
				HasError: true,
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

	bridge, err := GenerateGoBridge(schema, "Wallet", false)
	if err != nil {
		t.Fatalf("GenerateGoBridge: %v", err)
	}
	fset := token.NewFileSet()
	for name, src := range map[string][]byte{
		"wire.go":         bridge.WireGo,
		"bridge_cgo.go":   bridge.BridgeCgoGo,
		"handle_cgo.go":   bridge.HandleCgoGo,
		"handle_nocgo.go": bridge.HandlePure,
	} {
		if _, err := parser.ParseFile(fset, name, src, parser.AllErrors); err != nil {
			t.Fatalf("generated %s failed Go parse: %v\n%s", name, err, string(src))
		}
	}
	if !strings.Contains(string(bridge.WireGo), `"logos/rt"`) {
		t.Fatalf("expected logos/rt import in native wire.go:\n%s", string(bridge.WireGo))
	}
	if !strings.Contains(string(bridge.CHeader), "void Wallet_Free(uint8_t *ptr, size_t n);") {
		t.Fatalf("missing Wallet_Free in header:\n%s", string(bridge.CHeader))
	}

	ejectedBridge, err := GenerateGoBridge(schema, "Wallet", true)
	if err != nil {
		t.Fatalf("GenerateGoBridge(ejected): %v", err)
	}
	if !strings.Contains(string(ejectedBridge.WireGo), `"github.com/gosuda/loGos/rt"`) {
		t.Fatalf("expected ejected support module import in ejected wire.go:\n%s", string(ejectedBridge.WireGo))
	}

	sw, err := GenerateSwift(schema, "Wallet")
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
		"public static func newSigner(seed: Data) throws -> Signer",
		"public func sign(req: SignRequest) throws -> Outcome",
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
		"data class Approved(val value: Approved)",
		"class Signer internal constructor(private var _handle: ULong) : AutoCloseable",
		"fun newSigner(seed: ByteArray): Signer",
		"fun sign(req: SignRequest): Outcome",
		"data class SplitHostPortResult(val r0: String, val r1: Int)",
	} {
		if !strings.Contains(kotlinCode, needle) {
			t.Errorf("Kotlin output missing %q:\n%s", needle, kotlinCode)
		}
	}
	if !strings.Contains(string(kt.JNICSource), "JNIEXPORT jbyteArray JNICALL Java_example_com_wallet_WalletJni_nativeWalletFnNewSigner") {
		t.Errorf("JNI C output missing mangled NewSigner symbol:\n%s", string(kt.JNICSource))
	}
}

func TestEmitBindTreeAndValidation(t *testing.T) {
	if err := validateBindFlags(&bindFlags{target: "bad", format: "source", outDir: "x"}); err == nil {
		t.Fatal("expected error for invalid -target")
	}
	if err := validateBindFlags(&bindFlags{target: "all", format: "bad", outDir: "x"}); err == nil {
		t.Fatal("expected error for invalid -format")
	}
	if err := validateBindFlags(&bindFlags{target: "all", format: "source"}); err == nil {
		t.Fatal("expected error when both -o and --emit-go are empty")
	}

	outDir := filepath.Join(t.TempDir(), "out")
	schema := sampleWalletSchema(false)
	if err := emitBindTree(schema, "Wallet", "all", outDir, false, ""); err != nil {
		t.Fatalf("emitBindTree: %v", err)
	}
	expectedFiles := []string{
		filepath.Join(outDir, "go", "wire.go"),
		filepath.Join(outDir, "go", "bridge_cgo.go"),
		filepath.Join(outDir, "include", "CWallet.h"),
		filepath.Join(outDir, "ios", "Wallet.swift"),
		filepath.Join(outDir, "ios", "CWalletLogosBind", "module.modulemap"),
		filepath.Join(outDir, "android", "kotlin", "example", "com", "wallet", "Wallet.kt"),
		filepath.Join(outDir, "android", "jni", "wallet_logos_bind_jni.c"),
	}
	for _, f := range expectedFiles {
		if fi, err := os.Stat(f); err != nil || fi.Size() == 0 {
			t.Errorf("expected non-empty generated file %s (err=%v)", f, err)
		}
	}
}

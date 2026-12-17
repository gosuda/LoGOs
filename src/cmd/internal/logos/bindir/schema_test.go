// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindir

import "testing"

func TestDefaultPrefixAndSymbols(t *testing.T) {
	if got := DefaultPrefix("mobile_sdk"); got != "MobileSdk" {
		t.Fatalf("DefaultPrefix(mobile_sdk) = %q, want MobileSdk", got)
	}
	if got := DefaultPrefix("123"); got != "LogosBind" {
		t.Fatalf("DefaultPrefix(123) = %q, want LogosBind", got)
	}
	if got := CSymbol("wallet", "", "Sign"); got != "Wallet_Fn_Sign" {
		t.Fatalf("CSymbol fn = %q, want Wallet_Fn_Sign", got)
	}
	if got := CSymbol("wallet", "Client", "Sign"); got != "Wallet_Method_Client_Sign" {
		t.Fatalf("CSymbol method = %q, want Wallet_Method_Client_Sign", got)
	}
	if got := CHandleDeleteSymbol("wallet", "Client"); got != "Wallet_HandleDelete_Client" {
		t.Fatalf("CHandleDeleteSymbol = %q, want Wallet_HandleDelete_Client", got)
	}
	if got := CFreeSymbol("wallet"); got != "Wallet_Free" {
		t.Fatalf("CFreeSymbol = %q, want Wallet_Free", got)
	}
	if got := CNewTaskSymbol("wallet"); got != "Wallet_NewTask" {
		t.Fatalf("CNewTaskSymbol = %q, want Wallet_NewTask", got)
	}
	if got := CCancelTaskSymbol("wallet"); got != "Wallet_CancelTask" {
		t.Fatalf("CCancelTaskSymbol = %q, want Wallet_CancelTask", got)
	}
	if got := CStreamNextSymbol("wallet", "Client", "Events"); got != "Wallet_StreamNext_Method_Client_Events" {
		t.Fatalf("CStreamNextSymbol = %q", got)
	}
	if got := CStreamCloseSymbol("wallet"); got != "Wallet_StreamClose" {
		t.Fatalf("CStreamCloseSymbol = %q", got)
	}
	if got := CTrimMemorySymbol("wallet"); got != "Wallet_TrimMemory" {
		t.Fatalf("CTrimMemorySymbol = %q", got)
	}
}

func TestLowerCamel(t *testing.T) {
	cases := map[string]string{
		"Sign":       "sign",
		"KeyID":      "keyID",
		"URL":        "url",
		"HTTPClient": "httpClient",
		"already":    "already",
		"":           "value",
	}
	for in, want := range cases {
		if got := LowerCamel(in); got != want {
			t.Errorf("LowerCamel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSchemaValidate(t *testing.T) {
	var nilSchema *Schema
	if err := nilSchema.Validate(); err == nil {
		t.Fatal("expected error for nil schema")
	}
	empty := &Schema{PackageName: "p", ImportPath: "example.com/p"}
	if err := empty.Validate(); err == nil {
		t.Fatal("expected error for schema with no declarations")
	}
	ok := &Schema{
		PackageName: "p",
		ImportPath:  "example.com/p",
		Functions:   []FuncDecl{{Name: "Ping"}},
	}
	if err := ok.Validate(); err != nil {
		t.Fatalf("unexpected Validate error: %v", err)
	}
}

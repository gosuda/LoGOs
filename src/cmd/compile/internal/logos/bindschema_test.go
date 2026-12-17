// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/bindir"
)

func typecheckSourceForBind(t *testing.T, filename, src string, isLogos bool) *types2.Package {
	t.Helper()
	var mode syntax.Mode
	if isLogos {
		mode = syntax.LogosMode
	}
	f, err := syntax.Parse(syntax.NewFileBase(filename), strings.NewReader(src), func(err error) {
		t.Fatalf("parse error: %v", err)
	}, nil, mode)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	conf := types2.Config{
		Logos: isLogos,
		Error: func(err error) {
			t.Fatalf("typecheck error: %v", err)
		},
	}
	info := &types2.Info{
		Types: make(map[syntax.Expr]types2.TypeAndValue),
		Defs:  make(map[*syntax.Name]types2.Object),
		Uses:  make(map[*syntax.Name]types2.Object),
	}
	pkg, err := conf.Check("example.com/wallet", []*syntax.File{f}, info)
	if err != nil {
		t.Fatalf("check failed: %v", err)
	}
	return pkg
}

func TestExtractBindSchemaLogos(t *testing.T) {
	const src = `package wallet

type SignRequest struct {
	KeyID string
	Path  []uint32
	Memo  string?
	Skip  int ` + "`json:\"-\"`" + `
}

type Approved struct {
	Sig []byte
}

type Rejected struct {
	Reason string
}

type Outcome interface {
	Approved | Rejected
}

type Signer struct {
	secret []byte
}

func NewSigner(seed []byte) *Signer {
	return &Signer{secret: seed}
}

func (s *Signer) Sign(req *SignRequest) (Outcome, error) {
	return Approved{Sig: s.secret}, nil
}

func Verify(msg const []byte, tags map[string]int64) bool {
	return len(msg) > 0 && len(tags) >= 0
}
`
	pkg := typecheckSourceForBind(t, "wallet.lgo", src, true)
	schema := ExtractBindSchema(pkg, true)
	if err := schema.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !schema.LogosPackage {
		t.Fatal("expected LogosPackage=true")
	}
	if len(schema.Structs) != 3 {
		t.Fatalf("Structs count = %d (%v), want 3 (Approved, Rejected, SignRequest)", len(schema.Structs), schema.Structs)
	}
	var signReq *bindir.StructDecl
	for i := range schema.Structs {
		if schema.Structs[i].Name == "SignRequest" {
			signReq = &schema.Structs[i]
		}
	}
	if signReq == nil || len(signReq.Fields) != 3 {
		t.Fatalf("SignRequest fields = %+v, want 3 visible fields (Skip excluded)", signReq)
	}
	if signReq.Fields[2].Name != "Memo" || signReq.Fields[2].Type.Kind != bindir.KindOption || signReq.Fields[2].Type.Bare {
		t.Fatalf("Memo field = %+v, want non-bare option", signReq.Fields[2])
	}
	if len(schema.Unions) != 1 || schema.Unions[0].Name != "Outcome" || len(schema.Unions[0].Variants) != 2 {
		t.Fatalf("Unions = %+v, want Outcome with 2 variants", schema.Unions)
	}
	if len(schema.Handles) != 1 || schema.Handles[0].Name != "Signer" || len(schema.Handles[0].Methods) != 1 {
		t.Fatalf("Handles = %+v, want Signer with Sign method", schema.Handles)
	}
	signMethod := schema.Handles[0].Methods[0]
	if signMethod.Params[0].Type.Kind != bindir.KindNonNilPtr {
		t.Fatalf("Logos *SignRequest param = %+v, want KindNonNilPtr", signMethod.Params[0].Type)
	}
	if !signMethod.HasError || len(signMethod.Results) != 1 || signMethod.Results[0].Kind != bindir.KindUnion {
		t.Fatalf("Sign method results = %+v (hasErr=%v), want (Outcome, error)", signMethod.Results, signMethod.HasError)
	}
	if len(schema.Functions) != 2 {
		t.Fatalf("Functions = %+v, want NewSigner and Verify", schema.Functions)
	}
	if schema.Functions[0].Name != "NewSigner" || schema.Functions[0].Results[0].Kind != bindir.KindHandle || schema.Functions[0].Results[0].Nullable {
		t.Fatalf("NewSigner result = %+v, want non-nullable Signer handle", schema.Functions[0])
	}
}

func TestExtractBindSchemaPlainGoPointerIsOptional(t *testing.T) {
	const src = `package plain

type Config struct {
	Host string
	Port int32
}

type Client struct {
	host string
}

func Open(cfg *Config) *Client {
	return &Client{}
}
`
	pkg := typecheckSourceForBind(t, "plain.go", src, false)
	schema := ExtractBindSchema(pkg, false)
	if len(schema.Functions) != 1 {
		t.Fatalf("Functions = %+v, want Open", schema.Functions)
	}
	openFn := schema.Functions[0]
	if openFn.Params[0].Type.Kind != bindir.KindOption || !openFn.Params[0].Type.GoPtr {
		t.Fatalf("plain Go *Config param = %+v, want GoPtr KindOption", openFn.Params[0].Type)
	}
	if openFn.Results[0].Kind != bindir.KindHandle || !openFn.Results[0].Nullable {
		t.Fatalf("plain Go *Client result = %+v, want nullable handle", openFn.Results[0])
	}
}

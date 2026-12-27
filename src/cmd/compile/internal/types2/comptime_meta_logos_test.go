// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"go/constant"
	"strings"
	"testing"
)

func TestComptimeMetaIntrinsics(t *testing.T) {
	const src = `package sample

import "comptime"

type User struct {
	ID   int
	Name string
}

type NonComp struct {
	Items []string
}

const (
	userName   = comptime.TypeName[User]()
	userString = comptime.TypeString[User]()
	userPkg    = comptime.PkgPath[User]()
	userComp   = comptime.Comparable[User]()
	nonComp    = comptime.Comparable[NonComp]()
	userFields = comptime.NumField[User]()
)

func checkPreds() int {
	n := 0
	const if comptime.IsPointer[*User]() {
		n += 1
	}
	const if comptime.IsSlice[[]User]() {
		n += 10
	}
	const if comptime.IsMap[map[string]User]() {
		n += 100
	}
	return n
}
`
	f, err := syntax.Parse(syntax.NewFileBase("meta.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	info := &Info{
		Types: make(map[syntax.Expr]TypeAndValue),
		Defs:  make(map[*syntax.Name]Object),
		Uses:  make(map[*syntax.Name]Object),
	}
	conf := Config{Logos: true}
	pkg, err := conf.Check("example.com/app/sample", []*syntax.File{f}, info)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	wantConsts := map[string]string{
		"userName":   `"User"`,
		"userString": `"sample.User"`,
		"userPkg":    `"example.com/app/sample"`,
		"userComp":   "true",
		"nonComp":    "false",
		"userFields": "2",
	}
	for name, want := range wantConsts {
		obj, ok := pkg.Scope().Lookup(name).(*Const)
		if !ok || obj == nil {
			t.Fatalf("missing const %s", name)
		}
		got := obj.Val().ExactString()
		if obj.Val().Kind() == constant.Bool {
			if constant.BoolVal(obj.Val()) {
				got = "true"
			} else {
				got = "false"
			}
		}
		if got != want {
			t.Errorf("const %s = %s, want %s", name, got, want)
		}
	}
}

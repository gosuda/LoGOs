// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// The compiler lowers with types stored in syntax and a nil Info.Types;
// eject tests lower with the Types map. Either store must bind ownerless
// defaults to their declaration scope, keep unrelated expressions typed,
// and give the same native and ejected behavior.
func TestStructDefaultStorageParity(t *testing.T) {
	const src = `package main

const amount = 17

type A struct { __ int = 1 }
type A_ struct { x int = 2 }

const LogosDefault_A______2 = 3

type config struct {
	_, hidden int = amount
	items []int = []int{6}
	Public int = 19
	Opaque map[string]int
}

type PrivateBox[v, value2, value any] struct {
	hidden int = 7
}

type Box[Box any] struct { hidden int = 7 }

type Wrapped[Wrapped any, S ~[]Wrapped] Box[[]Wrapped]

func privateConfig() *config {
	cfg := &config{Public: 0}
	cfg.items[0] += cfg.hidden
	return cfg
}

func main() {
	if (A{}).__ != 1 || (A_{}).x != 2 || LogosDefault_A______2 != 3 {
		panic("default helper collided with a factory or user declaration")
	}

	if (PrivateBox[int, string, bool]{}).hidden != 7 {
		panic("missing private generic default")
	}

	if (Box[string]{}).hidden != 7 || (Wrapped[int, []int]{}).hidden != 7 {
		panic("missing private default with shadowing type parameter")
	}

	first := privateConfig()
	second := privateConfig()
	first.items[0]++
	println(first.hidden, first.Public, first.items[0], second.items[0])

	seed := 40000
	unrelated := uint16(seed)
	const key = "declared"
	type Cfg struct {
		N      int            = amount
		Values map[string]int = map[string]int{key: amount}
	}
	type Box[T any] struct {
		Items []T = []T{}
		N     int = amount
	}
	{
		const amount = 99
		const key = "shadow"
		type T int
		_ = amount
		_ = key
		_ = T(0)
		cfg := Cfg{}
		ptrs := []*Cfg{&Cfg{}, {}, {N: 23}}
		box := Box[string]{}
		boxes := []*Box[string]{{}, &Box[string]{N: 5}}
		cfgDeclared, cfgOK := cfg.Values["declared"]
		firstDeclared, firstOK := ptrs[0].Values["declared"]
		secondDeclared, secondOK := ptrs[1].Values["declared"]
		if !cfgOK || !firstOK || !secondOK {
			panic("missing declared default")
		}
		println(cfg.N, cfgDeclared, len(cfg.Values), ptrs[0].N, firstDeclared, ptrs[1].N, secondDeclared, ptrs[2].N, len(ptrs[2].Values), box.N, box.Items != nil, len(box.Items), boxes[0].N, boxes[0].Items != nil, boxes[1].N, boxes[1].Items != nil, unrelated)
	}
}
`
	const want = "17 0 24 23\n17 17 1 17 17 17 17 23 1 17 true 0 17 true 5 true 40000\n"
	for _, mode := range []struct {
		name   string
		syntax bool
	}{
		{name: "Types map"},
		{name: "StoreTypesInSyntax", syntax: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			data := []byte(src)
			fileBase := syntax.NewFileBase("defaultstorage.lgo")
			file := ejectParse(t, fileBase, data, syntax.LogosMode|syntax.CheckBranches)
			info := &types2.Info{
				StoreTypesInSyntax: mode.syntax,
				Instances:          make(map[*syntax.Name]types2.Instance),
				Defs:               make(map[*syntax.Name]types2.Object),
				Uses:               make(map[*syntax.Name]types2.Object),
				Implicits:          make(map[syntax.Node]types2.Object),
				Selections:         make(map[*syntax.SelectorExpr]*types2.Selection),
				Scopes:             make(map[syntax.Node]*types2.Scope),
			}
			if !mode.syntax {
				info.Types = make(map[syntax.Expr]types2.TypeAndValue)
			}
			var errs []string
			conf := types2.Config{
				Importer: &ejectImporter{pkgs: make(map[string]*types2.Package)},
				Error: func(err error) {
					if !types2.LogosWarnOnly(err) {
						errs = append(errs, err.Error())
					}
				},
				Logos:       true,
				LogosUnions: true,
			}
			pkg, _ := conf.Check("main", []*syntax.File{file}, info)
			if len(errs) != 0 {
				t.Fatalf("check field defaults: %v", errs)
			}
			edits := ejectLower(t, pkg, info, file, data)
			var unrelated syntax.Expr
			syntax.Inspect(file, func(n syntax.Node) bool {
				if as, ok := n.(*syntax.AssignStmt); ok && as.Op == syntax.Def {
					if name, ok := as.Lhs.(*syntax.Name); ok && name.Value == "unrelated" {
						unrelated = as.Rhs
					}
				}
				return unrelated == nil
			})
			if unrelated == nil {
				t.Fatal("lowered tree lost the unrelated conversion")
			}
			if got := info.TypeOf(unrelated); got == nil || !types2.Identical(got, types2.Typ[types2.Uint16]) {
				t.Fatalf("unrelated conversion type after lowering = %v, want uint16", got)
			}
			ejected, err := ApplyEdits(data, fileBase, edits)
			if err != nil {
				t.Fatalf("eject field defaults: %v", err)
			}
			var native bytes.Buffer
			if _, err := syntax.Fprint(&native, file, 0); err != nil {
				t.Fatalf("print lowered field defaults: %v", err)
			}
			t.Run("native tree", func(t *testing.T) {
				runStructDefaultGo(t, native.Bytes(), want)
			})
			t.Run("ejected text", func(t *testing.T) {
				runStructDefaultGo(t, ejected, want)
			})
		})
	}
}

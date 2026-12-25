// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

func makeBenchAST() []syntax.Node {
	pos := syntax.Pos{}
	var nodes []syntax.Node
	for range 20 {
		id := syntax.NewName(pos, "x")
		rhs := syntax.NewName(pos, "y")
		call := callOf(pos, syntax.NewName(pos, "fn"), []syntax.Expr{id, rhs})
		nodes = append(nodes,
			at(&syntax.ConstDecl{NameList: []*syntax.Name{id}, Type: id, Values: call}, pos),
			at(&syntax.VarDecl{NameList: []*syntax.Name{id}, Type: id, Values: call}, pos),
			at(&syntax.CompositeLit{Type: id, ElemList: []syntax.Expr{id, rhs}}, pos),
			at(&syntax.KeyValueExpr{Key: id, Value: rhs}, pos),
			at(&syntax.ParenExpr{X: id}, pos),
			at(&syntax.SelectorExpr{X: id, Sel: id}, pos),
			at(&syntax.IndexExpr{X: id, Index: rhs}, pos),
			at(&syntax.SliceExpr{X: id, Index: [3]syntax.Expr{id, rhs, nil}}, pos),
			at(&syntax.AssertExpr{X: id, Type: rhs}, pos),
			at(&syntax.Operation{Op: syntax.Add, X: id, Y: rhs}, pos),
			call,
			at(&syntax.ListExpr{ElemList: []syntax.Expr{id, rhs}}, pos),
			at(&syntax.ArrayType{Len: id, Elem: rhs}, pos),
			at(&syntax.SliceType{Elem: id}, pos),
			at(&syntax.Field{Name: id, Type: rhs}, pos),
			at(&syntax.MapType{Key: id, Value: rhs}, pos),
			at(&syntax.ChanType{Elem: id}, pos),
			at(&syntax.ExprStmt{X: call}, pos),
			at(&syntax.SendStmt{Chan: id, Value: rhs}, pos),
			at(&syntax.AssignStmt{Lhs: id, Rhs: rhs}, pos),
			at(&syntax.ReturnStmt{Results: id}, pos),
			at(&syntax.IfStmt{Cond: id, Then: blockOf(pos, nil)}, pos),
			at(&syntax.ForStmt{Cond: id, Body: blockOf(pos, nil)}, pos),
			at(&syntax.SwitchStmt{Tag: id}, pos),
			at(&syntax.RangeClause{Lhs: id, X: rhs}, pos),
			at(&syntax.CaseClause{Cases: id}, pos),
			// LoGOs-specific nodes
			at(&syntax.TryExpr{X: id}, pos),
			at(&syntax.SpreadExpr{X: id}, pos),
			at(&syntax.InterpExpr{Parts: []string{"a=", " b="}, Exprs: []syntax.Expr{id, rhs}}, pos),
			at(&syntax.OptionType{Elem: id}, pos),
			at(&syntax.CoalesceExpr{X: id, Y: rhs}, pos),
			at(&syntax.OptSelectExpr{X: id, Sel: id}, pos),
			at(&syntax.ConstType{Elem: id}, pos),
			at(&syntax.ErrdeferStmt{Call: call}, pos),
			at(&syntax.YieldStmt{Value: id}, pos),
			at(&syntax.ScopeDeferStmt{Call: call}, pos),
			at(&syntax.GroupStmt{Ctx: id, Limit: rhs, Body: blockOf(pos, nil)}, pos),
			at(&syntax.SwitchExpr{Tag: id}, pos),
			at(&syntax.ArmClause{Cases: id, Body: rhs}, pos),
			at(&syntax.AssertedStruct{Asserts: []syntax.Expr{id}, Struct: at(&syntax.StructType{}, pos)}, pos),
			at(&syntax.PropertyType{Type: id}, pos),
			at(&syntax.FieldDefault{Type: id, Default: rhs}, pos),
			at(&syntax.ConstForStmt{Field: id, Range: rhs, Body: blockOf(pos, nil)}, pos),
			at(&syntax.FieldProjExpr{X: id, Field: id}, pos),
			at(&syntax.TupleLit{Elems: []syntax.Expr{id, rhs}}, pos),
			at(&syntax.LambdaExpr{Params: []*syntax.Name{id}, Body: rhs}, pos),
			at(&syntax.ConstIfStmt{Cond: id, Then: blockOf(pos, nil)}, pos),
			at(&syntax.ConstSwitchStmt{Targ: id, Cases: []*syntax.ConstSwitchCase{{Elems: []syntax.ConstSwitchCaseElem{{Type: rhs}}}}}, pos),
		)
	}
	return nodes
}

func makeBenchInterp() (*syntax.InterpExpr, []interpOperand, interpNames) {
	pos := syntax.Pos{}
	e := at(&syntax.InterpExpr{
		Parts: []string{"a=", ",b=", ",c=", ",d=", ",e="},
		Exprs: []syntax.Expr{
			syntax.NewName(pos, "i"),
			syntax.NewName(pos, "u"),
			syntax.NewName(pos, "f"),
			syntax.NewName(pos, "b"),
		},
	}, pos)
	ops := []interpOperand{
		{kind: types2.LogosInterpInt},
		{kind: types2.LogosInterpUint},
		{kind: types2.LogosInterpFloat64},
		{kind: types2.LogosInterpBool},
	}
	names := interpNames{builtin: nameOf, selector: interpTextSelector}
	return e, ops, names
}

func BenchmarkReplaceFieldExprs(b *testing.B) {
	nodes := makeBenchAST()
	repl := func(e syntax.Expr) syntax.Expr { return e }
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		for _, n := range nodes {
			replaceFieldExprs(n, repl)
		}
	}
}

func TestReplaceFieldExprsCoverage(t *testing.T) {
	pos := syntax.Pos{}
	sentinel := func(name string) *syntax.Name { return syntax.NewName(pos, name) }
	target := sentinel("OLD")
	replacement := sentinel("NEW")
	repl := func(e syntax.Expr) syntax.Expr {
		if e == target {
			return replacement
		}
		return e
	}

	cases := []struct {
		name string
		node syntax.Node
		get  func() syntax.Expr
	}{
		{"ConstDecl.Type", at(&syntax.ConstDecl{Type: target}, pos), nil},
		{"VarDecl.Values", at(&syntax.VarDecl{Values: target}, pos), nil},
		{"CompositeLit.ElemList", at(&syntax.CompositeLit{ElemList: []syntax.Expr{target}}, pos), nil},
		{"KeyValueExpr.Key", at(&syntax.KeyValueExpr{Key: target, Value: sentinel("v")}, pos), nil},
		{"ParenExpr.X", at(&syntax.ParenExpr{X: target}, pos), nil},
		{"SelectorExpr.X", at(&syntax.SelectorExpr{X: target, Sel: sentinel("f")}, pos), nil},
		{"IndexExpr.Index", at(&syntax.IndexExpr{X: sentinel("a"), Index: target}, pos), nil},
		{"SliceExpr.Index", at(&syntax.SliceExpr{X: sentinel("a"), Index: [3]syntax.Expr{nil, target, nil}}, pos), nil},
		{"AssertExpr.Type", at(&syntax.AssertExpr{X: sentinel("x"), Type: target}, pos), nil},
		{"Operation.Y", at(&syntax.Operation{Op: syntax.Add, X: sentinel("a"), Y: target}, pos), nil},
		{"CallExpr.ArgList", callOf(pos, sentinel("fn"), []syntax.Expr{target}), nil},
		{"ArrayType.Len", at(&syntax.ArrayType{Len: target, Elem: sentinel("int")}, pos), nil},
		{"Field.Type", at(&syntax.Field{Type: target}, pos), nil},
		{"AssignStmt.Rhs", at(&syntax.AssignStmt{Lhs: sentinel("a"), Rhs: target}, pos), nil},
		{"IfStmt.Cond", at(&syntax.IfStmt{Cond: target, Then: blockOf(pos, nil)}, pos), nil},
		{"TryExpr.X", at(&syntax.TryExpr{X: target}, pos), nil},
		{"SpreadExpr.X", at(&syntax.SpreadExpr{X: target}, pos), nil},
		{"InterpExpr.Exprs", at(&syntax.InterpExpr{Parts: []string{"", ""}, Exprs: []syntax.Expr{target}}, pos), nil},
		{"OptionType.Elem", at(&syntax.OptionType{Elem: target}, pos), nil},
		{"CoalesceExpr.Y", at(&syntax.CoalesceExpr{X: sentinel("a"), Y: target}, pos), nil},
		{"OptSelectExpr.X", at(&syntax.OptSelectExpr{X: target, Sel: sentinel("f")}, pos), nil},
		{"ConstType.Elem", at(&syntax.ConstType{Elem: target}, pos), nil},
		{"ErrdeferStmt.Call", at(&syntax.ErrdeferStmt{Call: target}, pos), nil},
		{"YieldStmt.Value", at(&syntax.YieldStmt{Value: target}, pos), nil},
		{"ScopeDeferStmt.Call", at(&syntax.ScopeDeferStmt{Call: target}, pos), nil},
		{"GroupStmt.Limit", at(&syntax.GroupStmt{Ctx: sentinel("ctx"), Limit: target, Body: blockOf(pos, nil)}, pos), nil},
		{"SwitchExpr.Tag", at(&syntax.SwitchExpr{Tag: target}, pos), nil},
		{"ArmClause.Body", at(&syntax.ArmClause{Cases: sentinel("c"), Body: target}, pos), nil},
		{"AssertedStruct.Asserts", at(&syntax.AssertedStruct{Asserts: []syntax.Expr{target}, Struct: at(&syntax.StructType{}, pos)}, pos), nil},
		{"PropertyType.Type", at(&syntax.PropertyType{Type: target}, pos), nil},
		{"FieldDefault.Default", at(&syntax.FieldDefault{Type: sentinel("int"), Default: target}, pos), nil},
		{"ConstForStmt.Range", at(&syntax.ConstForStmt{Field: sentinel("f"), Range: target, Body: blockOf(pos, nil)}, pos), nil},
		{"FieldProjExpr.X", at(&syntax.FieldProjExpr{X: target, Field: sentinel("f")}, pos), nil},
		{"TupleLit.Elems", at(&syntax.TupleLit{Elems: []syntax.Expr{target}}, pos), nil},
		{"LambdaExpr.Body", at(&syntax.LambdaExpr{Params: []*syntax.Name{sentinel("x")}, Body: target}, pos), nil},
		{"ConstIfStmt.Cond", at(&syntax.ConstIfStmt{Cond: target, Then: blockOf(pos, nil)}, pos), nil},
		{"ConstSwitchStmt.CaseElem", at(&syntax.ConstSwitchStmt{Targ: sentinel("T"), Cases: []*syntax.ConstSwitchCase{{Elems: []syntax.ConstSwitchCaseElem{{Type: target}}}}}, pos), nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			replaceFieldExprs(tc.node, repl)
			foundOld, foundNew := false, false
			syntax.Inspect(tc.node, func(n syntax.Node) bool {
				if n == target {
					foundOld = true
				}
				if n == replacement {
					foundNew = true
				}
				return true
			})
			if foundOld || !foundNew {
				t.Fatalf("%s: foundOld=%v foundNew=%v after replaceFieldExprs", tc.name, foundOld, foundNew)
			}
		})
	}
}

func BenchmarkInterpBound(b *testing.B) {
	e, ops, names := makeBenchInterp()
	b.ReportAllocs()
	b.ResetTimer()
	var sink syntax.Expr
	for b.Loop() {
		sink = interpBound(e, ops, names)
	}
	_ = sink
}

func TestInterpBoundFolding(t *testing.T) {
	e, ops, names := makeBenchInterp()
	got := interpBound(e, ops, names)
	lit, ok := got.(*syntax.BasicLit)
	if !ok {
		t.Fatalf("interpBound(all fixed) returned %T (%s), want *syntax.BasicLit", got, syntax.String(got))
	}
	want := fmt.Sprintf("%d", len("a=")+len(",b=")+len(",c=")+len(",d=")+len(",e=")+interpIntBound+interpIntBound+interpFloatBound+interpBoolBound)
	if lit.Value != want {
		t.Fatalf("interpBound(all fixed) = %q, want %q", lit.Value, want)
	}

	pos := syntax.Pos{}
	eDynOnly := at(&syntax.InterpExpr{
		Parts: []string{"", "", ""},
		Exprs: []syntax.Expr{syntax.NewName(pos, "s1"), syntax.NewName(pos, "s2")},
	}, pos)
	gotDynOnly := interpBound(eDynOnly, []interpOperand{{kind: types2.LogosInterpString}, {kind: types2.LogosInterpString}}, names)
	if s := syntax.String(gotDynOnly); s != "len(_logos_v0) + len(_logos_v1)" {
		t.Fatalf("interpBound(dyn only) = %q, want %q", s, "len(_logos_v0) + len(_logos_v1)")
	}

	eMixed := at(&syntax.InterpExpr{
		Parts: []string{"id=", " s=", ""},
		Exprs: []syntax.Expr{syntax.NewName(pos, "id"), syntax.NewName(pos, "s")},
	}, pos)
	gotMixed := interpBound(eMixed, []interpOperand{{kind: types2.LogosInterpInt}, {kind: types2.LogosInterpString}}, names)
	if s := syntax.String(gotMixed); s != "26 + len(_logos_v1)" {
		t.Fatalf("interpBound(mixed) = %q, want %q", s, "26 + len(_logos_v1)")
	}
}

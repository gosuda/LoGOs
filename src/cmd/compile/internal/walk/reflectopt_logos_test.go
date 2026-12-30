// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"go/constant"
	"slices"
	"testing"

	"cmd/compile/internal/ir"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
	"cmd/internal/src"
)

func TestReflectOptRetainsFoldedIndexEffects(t *testing.T) {
	fn := regionTestFn()
	defer func() { ir.CurFunc = nil }()

	intType := types.Types[types.TINT]
	strType := types.Types[types.TSTRING]
	structTyp := eqPinStruct(t)

	step1 := typecheck.TempAt(src.NoXPos, fn, intType)
	step2 := typecheck.TempAt(src.NoXPos, fn, intType)
	stmt1 := typecheck.Stmt(ir.NewAssignStmt(src.NoXPos, step1, logosTypedConst(src.NoXPos, intType, constant.MakeInt64(11))))
	stmt2 := typecheck.Stmt(ir.NewAssignStmt(src.NoXPos, step2, logosTypedConst(src.NoXPos, intType, constant.MakeInt64(22))))

	foldedIdx := ir.InitExpr(ir.Nodes{stmt1}, logosTypedConst(src.NoXPos, intType, constant.MakeInt64(0)))
	foldedIdx2 := ir.InitExpr(ir.Nodes{stmt2}, foldedIdx)
	val, idxInit, ok := logosConstIntWithInit(foldedIdx2)
	if !ok || val != 0 || len(idxInit) != 2 || idxInit[0] != stmt2 || idxInit[1] != stmt1 {
		t.Fatalf("logosConstIntWithInit = (%d, %v, %v), want (0, [stmt2, stmt1], true)", val, idxInit, ok)
	}

	foldedKey := ir.InitExpr(ir.Nodes{stmt1}, logosTypedConst(src.NoXPos, strType, constant.MakeString("ID")))
	sval, keyInit, ok := logosConstStringWithInit(foldedKey)
	if !ok || sval != "ID" || len(keyInit) != 1 || keyInit[0] != stmt1 {
		t.Fatalf("logosConstStringWithInit = (%q, %v, %v), want (\"ID\", [stmt1], true)", sval, keyInit, ok)
	}

	recvTmp := typecheck.TempAt(src.NoXPos, fn, structTyp)
	impureRecv := ir.InitExpr(ir.Nodes{stmt1}, recvTmp)
	wrappedSel, ok := logosWrapValueStep(src.NoXPos, nil, impureRecv, types.LocalPkg.Lookup("ID"), ir.Nodes{stmt2})
	if !ok || len(wrappedSel.Init()) != 2 || wrappedSel.Init()[1] != stmt2 {
		t.Fatalf("logosWrapValueStep init = %v (ok=%v), want receiver eval followed by stmt2", wrappedSel.Init(), ok)
	}
	firstAs, ok := wrappedSel.Init()[0].(*ir.AssignStmt)
	if !ok || firstAs.Y != impureRecv {
		t.Fatalf("logosWrapValueStep init[0] = %v, want receiver temp assignment before index init", wrappedSel.Init()[0])
	}

	pureSel, ok := logosWrapValueStep(src.NoXPos, nil, recvTmp, types.LocalPkg.Lookup("ID"), ir.Nodes{stmt2})
	if !ok || len(pureSel.Init()) != 2 || pureSel.Init()[1] != stmt2 {
		t.Fatalf("logosWrapValueStep pure init = %v (ok=%v), want receiver snapshot followed by stmt2", pureSel.Init(), ok)
	}
	pureAs, ok := pureSel.Init()[0].(*ir.AssignStmt)
	if !ok || pureAs.Y != recvTmp {
		t.Fatalf("logosWrapValueStep pure init[0] = %v, want receiver snapshot before index init", pureSel.Init()[0])
	}

	var emitted ir.Nodes
	logosEmitEffects(&emitted, src.NoXPos, []logosReflectEffect{
		{expr: recvTmp},
		{expr: impureRecv},
		{stmt: stmt2},
	}, nil, nil)
	if len(emitted) != 2 || emitted[1] != stmt2 {
		t.Fatalf("logosEmitEffects = %v, want [blankAssign(impureRecv), stmt2]", emitted)
	}
}

func TestReflectOptFieldByNameBFSAndRelations(t *testing.T) {
	fn := regionTestFn()
	defer func() { ir.CurFunc = nil }()

	intType := types.Types[types.TINT]
	strType := types.Types[types.TSTRING]
	byteSlice := types.NewSlice(types.Types[types.TUINT8])
	arr2Int := types.NewArray(intType, 2)

	makeNamedStruct := func(name string, fields ...*types.Field) *types.Type {
		st := types.NewStruct(fields)
		decl := ir.NewDeclNameAt(src.NoXPos, ir.OTYPE, types.LocalPkg.Lookup(name))
		nt := types.NewNamed(decl)
		nt.SetUnderlying(st)
		types.CalcSize(nt)
		return nt
	}

	embA := makeNamedStruct("ReflectOptEmbA",
		types.NewField(src.NoXPos, types.LocalPkg.Lookup("Shared"), intType),
		types.NewField(src.NoXPos, types.LocalPkg.Lookup("OnlyA"), strType),
	)
	embB := makeNamedStruct("ReflectOptEmbB",
		types.NewField(src.NoXPos, types.LocalPkg.Lookup("Shared"), intType),
		types.NewField(src.NoXPos, types.LocalPkg.Lookup("OnlyB"), intType),
	)
	fEmbA := types.NewField(src.NoXPos, embA.Sym(), embA)
	fEmbA.Embedded = 1
	fEmbB := types.NewField(src.NoXPos, embB.Sym(), types.NewPtr(embB))
	fEmbB.Embedded = 1
	outer := makeNamedStruct("ReflectOptOuter",
		fEmbA,
		fEmbB,
		types.NewField(src.NoXPos, types.LocalPkg.Lookup("Top"), intType),
	)

	if sf, found, valid := logosEvalFieldByName(outer, "Top"); !valid || !found || !slices.Equal(sf.index, []int{2}) {
		t.Fatalf("FieldByName(Top) = (%v, %v, %v), want index [2]", sf, found, valid)
	}
	if sf, found, valid := logosEvalFieldByName(outer, "OnlyA"); !valid || !found || !slices.Equal(sf.index, []int{0, 1}) {
		t.Fatalf("FieldByName(OnlyA) = (%v, %v, %v), want index [0 1]", sf, found, valid)
	}
	if sf, found, valid := logosEvalFieldByName(outer, "OnlyB"); !valid || !found || !slices.Equal(sf.index, []int{1, 1}) {
		t.Fatalf("FieldByName(OnlyB) = (%v, %v, %v), want index [1 1]", sf, found, valid)
	}
	if _, found, valid := logosEvalFieldByName(outer, "Shared"); !valid || found {
		t.Fatalf("FieldByName(Shared) = (found=%v, valid=%v), want ambiguous annihilation (false, true)", found, valid)
	}
	if sf, ok := logosEvalFieldByIndex(outer, []int{1, 1}); !ok || sf.field.Sym.Name != "OnlyB" || !slices.Equal(sf.index, []int{1}) {
		t.Fatalf("FieldByIndex([1 1]) = (%v, %v), want OnlyB with leaf index [1]", sf, ok)
	}

	if conv, ok := logosIRReflectConvertibleTo(byteSlice, strType); !ok || !conv {
		t.Fatal("expected string->[]byte to be convertible")
	}
	if conv, ok := logosIRReflectConvertibleTo(arr2Int, types.NewSlice(intType)); !ok || !conv {
		t.Fatal("expected []int->[2]int to be convertible")
	}
	if conv, ok := logosIRReflectConvertibleTo(strType, types.Types[types.TFLOAT64]); !ok || conv {
		t.Fatal("did not expect float64->string to be convertible")
	}

	// Distinct block-scoped types with the same base name after Vargen stripping
	// match reflect.haveIdenticalType(..., cmpTags=false) in ConvertibleTo, while
	// remaining distinct for AssignableTo.
	makeScopedInt := func(symName string) *types.Type {
		decl := ir.NewDeclNameAt(src.NoXPos, ir.OTYPE, types.LocalPkg.Lookup(symName))
		nt := types.NewNamed(decl)
		nt.SetUnderlying(intType)
		types.CalcSize(nt)
		return nt
	}
	scopedT1 := makeScopedInt("ScopedLocal·1")
	scopedT2 := makeScopedInt("ScopedLocal·2")
	scopedOther := makeScopedInt("OtherLocal·1")
	if conv, ok := logosIRReflectConvertibleTo(types.NewSlice(scopedT2), types.NewSlice(scopedT1)); !ok || !conv {
		t.Fatalf("expected []ScopedLocal·1 -> []ScopedLocal·2 ConvertibleTo=(true,true), got (%v,%v)", conv, ok)
	}
	if logosIRReflectAssignableTo(types.NewSlice(scopedT2), types.NewSlice(scopedT1)) {
		t.Fatal("did not expect []ScopedLocal·1 -> []ScopedLocal·2 to be AssignableTo")
	}
	if conv, ok := logosIRReflectConvertibleTo(types.NewSlice(scopedOther), types.NewSlice(scopedT1)); !ok || conv {
		t.Fatalf("did not expect []ScopedLocal·1 -> []OtherLocal·1 ConvertibleTo, got (%v,%v)", conv, ok)
	}
	biChan := types.NewChan(intType, types.Cboth)
	recvChan := types.NewChan(intType, types.Crecv)
	if !logosIRReflectAssignableTo(recvChan, biChan) || logosIRReflectAssignableTo(biChan, recvChan) {
		t.Fatal("unexpected channel direction assignability result")
	}

	localOuter := typecheck.TempAt(src.NoXPos, fn, outer)
	selTop := typecheck.Expr(ir.NewSelectorExpr(src.NoXPos, ir.ODOT, localOuter, types.LocalPkg.Lookup("Top")))
	addrTop := typecheck.Expr(ir.NewAddrExpr(src.NoXPos, selTop))
	lval, typ, ok := logosExtractFixedAddrLval(addrTop)
	if !ok || lval == nil || lval.base != localOuter || len(lval.path) != 1 || lval.path[0].Name != "Top" || !types.Identical(typ, intType) {
		t.Fatalf("logosExtractFixedAddrLval(&localOuter.Top) = (%+v, %v, %v)", lval, typ, ok)
	}

	pass := &logosReflectOptPass{fn: fn}
	var snapInit ir.Nodes
	snapped := pass.snapshotValue(&snapInit, src.NoXPos, selTop)
	snapTmp, ok := snapped.(*ir.Name)
	if !ok || !ir.IsAutoTmp(snapTmp) || len(snapInit) != 2 || snapInit[0].Op() != ir.ODCL || snapInit[1].Op() != ir.OAS {
		t.Fatalf("snapshotValue(selTop) = (%v, init=%v), want fresh AutoTemp with [ODCL, OAS]", snapped, snapInit)
	}

	// Verify logosResolveValueOfAddrArg preserves defined pointer types whose
	// pointee matches &x (e.g. `type IntPtr *int; IntPtr(&x)`) while rejecting
	// representation-preserving pointer conversions that change the pointee type
	// (e.g. `(*ScopedLocal·1)(&x)`).
	reflectPkg := types.NewPkg("reflect", "reflect")
	valType := types.NewNamed(ir.NewDeclNameAt(src.NoXPos, ir.OTYPE, reflectPkg.Lookup("Value")))
	valType.SetUnderlying(types.NewStruct(nil))
	anyType := types.Types[types.TINTER]
	valueOfFn := ir.NewNameAt(src.NoXPos, reflectPkg.Lookup("ValueOf"), types.NewSignature(nil,
		[]*types.Field{types.NewField(src.NoXPos, types.LocalPkg.Lookup("i"), anyType)},
		[]*types.Field{types.NewField(src.NoXPos, nil, valType)},
	))
	valueOfFn.Class = ir.PFUNC

	definedPtrDecl := ir.NewDeclNameAt(src.NoXPos, ir.OTYPE, types.LocalPkg.Lookup("DefinedIntPtr"))
	definedIntPtr := types.NewNamed(definedPtrDecl)
	definedIntPtr.SetUnderlying(types.NewPtr(intType))
	types.CalcSize(definedIntPtr)

	samePointeeConv := ir.NewConvExpr(src.NoXPos, ir.OCONVNOP, definedIntPtr, addrTop)
	samePointeeConv.SetTypecheck(1)
	samePointeeBox := ir.NewConvExpr(src.NoXPos, ir.OCONVIFACE, anyType, samePointeeConv)
	samePointeeBox.SetTypecheck(1)
	samePointeeCall := ir.NewCallExpr(src.NoXPos, ir.OCALLFUNC, valueOfFn, []ir.Node{samePointeeBox})
	samePointeeCall.SetType(valType)
	samePointeeCall.SetTypecheck(1)
	if gotTyp, gotAddr, _, ok := logosResolveValueOfAddrArg(samePointeeCall); !ok || gotAddr == nil || !types.Identical(gotTyp, intType) {
		t.Fatalf("expected DefinedIntPtr(&localOuter.Top) to resolve to int addressable lval, got (%v, %+v, %v)", gotTyp, gotAddr, ok)
	}

	diffPointeeConv := ir.NewConvExpr(src.NoXPos, ir.OCONVNOP, types.NewPtr(scopedT1), addrTop)
	diffPointeeConv.SetTypecheck(1)
	diffPointeeBox := ir.NewConvExpr(src.NoXPos, ir.OCONVIFACE, anyType, diffPointeeConv)
	diffPointeeBox.SetTypecheck(1)
	diffPointeeCall := ir.NewCallExpr(src.NoXPos, ir.OCALLFUNC, valueOfFn, []ir.Node{diffPointeeBox})
	diffPointeeCall.SetType(valType)
	diffPointeeCall.SetTypecheck(1)
	if gotTyp, gotAddr, _, ok := logosResolveValueOfAddrArg(diffPointeeCall); ok {
		t.Fatalf("expected (*ScopedLocal·1)(&localOuter.Top) to reject mismatched pointee folding, got (%v, %+v, %v)", gotTyp, gotAddr, ok)
	}
}

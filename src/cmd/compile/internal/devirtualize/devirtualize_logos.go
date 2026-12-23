// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package devirtualize

import (
	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types"
)

func promotedMethod(typ *types.Type, sym *types.Sym) *types.Field {
	baseTyp := types.ReceiverBaseType(typ)
	if baseTyp == nil || baseTyp.IsInterface() {
		return nil
	}
	typecheck.CalcMethods(baseTyp)
	for _, f := range baseTyp.AllMethods() {
		if f.Sym == sym && f.Embedded != 0 && !types.IsInterfaceMethod(f.Type) {
			if typ.IsPtr() && typ.Sym() != nil || !types.IsMethodApplicable(typ, f) {
				return nil
			}
			return f
		}
	}
	return nil
}

func devirtualizePromoted(call *ir.CallExpr, sel *ir.SelectorExpr, typ *types.Type, dt *ir.TypeAssertExpr) {
	fn := typecheck.NewMethodExpr(sel.Pos(), typ, sel.Sel)
	if base.Flag.LowerM != 0 {
		base.WarnfAt(call.Pos(), "devirtualizing %v to %v", sel, typ)
	}
	args := make([]ir.Node, 1+len(call.Args))
	args[0] = typecheck.Expr(dt)
	copy(args[1:], call.Args)
	call.SetOp(ir.OCALLFUNC)
	call.Fun = fn
	call.Args = args
	types.CheckSize(fn.Type())
	switch ft := fn.Type(); ft.NumResults() {
	case 0:
	case 1:
		call.SetType(ft.Result(0).Type)
	default:
		call.SetType(ft.ResultsTuple())
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"go/constant"
	"slices"
	"strconv"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

const (
	interpConvPkg   = "_logos_strconv"
	interpUnsafePkg = "_logos_unsafe"
	interpFmtPkg    = "_logos_fmt"
	interpBuf       = "_logos_b"
	interpVal       = "_logos_v%d"
	interpStr       = "_logos_s%d"
)

const (
	interpIntBound   = 20
	interpFloatBound = 24
	interpBoolBound  = 5
)

func InterpFixedBytes(parts []string, kinds []types2.LogosInterpKind) int {
	n := 0
	for _, part := range parts {
		n += len(part)
	}
	for _, k := range kinds {
		n += interpFixedWidth(k)
	}
	return n
}

func interpFixedWidth(k types2.LogosInterpKind) int {
	switch k {
	case types2.LogosInterpInt, types2.LogosInterpUint:
		return interpIntBound
	case types2.LogosInterpFloat32, types2.LogosInterpFloat64:
		return interpFloatBound
	case types2.LogosInterpBool:
		return interpBoolBound
	}
	return 0
}

var interpKinds = make(map[*syntax.InterpExpr][]types2.LogosInterpKind)

func (fl *fileLower) collectInterpKinds() {
	syntax.Inspect(fl.file, func(n syntax.Node) bool {
		if fl.interpDeferred(n) {
			return false
		}
		e, ok := n.(*syntax.InterpExpr)
		if !ok || len(e.Exprs) == 0 {
			return true
		}
		if _, done := interpKinds[e]; done {
			return true
		}
		kinds := make([]types2.LogosInterpKind, len(e.Exprs))
		for i, op := range e.Exprs {
			t := fl.pkg.info.TypeOf(op)
			k, ok := types2.LogosInterpKindOf(t)
			if !ok {
				if base.Errors() > 0 {
					return true
				}
				base.Fatalf("logos: interpolation operand at %s has unexpected type %s", op.Pos().String(), t)
			}
			kinds[i] = k
		}
		interpKinds[e] = kinds
		return true
	})
}

func (fl *fileLower) interpDeferred(n syntax.Node) bool {
	switch n := n.(type) {
	case *syntax.ConstForStmt:
		return true
	case *syntax.FuncDecl:
		if fl.pkg.ctExp == nil {
			return false
		}
		template := fl.pkg.ctExp.byDecl[n]
		return template != nil && !template.forward
	case syntax.Stmt:
		return fl.pkg.info.LogosConstIfDead[n]
	}
	return false
}

func interpLitsUnder(root syntax.Node) []*syntax.InterpExpr {
	var lits []*syntax.InterpExpr
	syntax.Inspect(root, func(n syntax.Node) bool {
		if e, ok := n.(*syntax.InterpExpr); ok {
			lits = append(lits, e)
		}
		return true
	})
	slices.SortFunc(lits, func(a, b *syntax.InterpExpr) int {
		return len(a.Raw) - len(b.Raw)
	})
	return lits
}

func (fl *fileLower) lowerInterp() {
	needConv := fl.interpNeedConv
	for _, e := range interpLitsUnder(fl.file) {
		kinds := interpKinds[e]
		delete(interpKinds, e)
		if kinds == nil && len(e.Exprs) > 0 && base.Errors() > 0 {
			continue
		}
		need, _ := fl.lowerInterpExpr(e, kinds)
		needConv = needConv || need
	}
	fl.flushInnerFirst()
	fl.needRT = fl.needRT || needConv
}

func replaceExprField(slot *syntax.Expr, repl func(syntax.Expr) syntax.Expr) {
	if *slot != nil {
		*slot = repl(*slot)
	}
}

func replaceExprSlice(list []syntax.Expr, repl func(syntax.Expr) syntax.Expr) {
	for i, e := range list {
		if e != nil {
			list[i] = repl(e)
		}
	}
}

func replaceFieldExprs(n syntax.Node, repl func(syntax.Expr) syntax.Expr) {
	switch n := n.(type) {
	case *syntax.ConstDecl:
		replaceExprField(&n.Type, repl)
		replaceExprField(&n.Values, repl)
	case *syntax.VarDecl:
		replaceExprField(&n.Type, repl)
		replaceExprField(&n.Values, repl)
	case *syntax.TypeDecl:
		replaceExprField(&n.Type, repl)
	case *syntax.CompositeLit:
		replaceExprField(&n.Type, repl)
		replaceExprSlice(n.ElemList, repl)
	case *syntax.KeyValueExpr:
		replaceExprField(&n.Key, repl)
		replaceExprField(&n.Value, repl)
	case *syntax.ParenExpr:
		replaceExprField(&n.X, repl)
	case *syntax.SelectorExpr:
		replaceExprField(&n.X, repl)
	case *syntax.IndexExpr:
		replaceExprField(&n.X, repl)
		replaceExprField(&n.Index, repl)
	case *syntax.SliceExpr:
		replaceExprField(&n.X, repl)
		replaceExprSlice(n.Index[:], repl)
	case *syntax.AssertExpr:
		replaceExprField(&n.X, repl)
		replaceExprField(&n.Type, repl)
	case *syntax.TypeSwitchGuard:
		replaceExprField(&n.X, repl)
	case *syntax.Operation:
		replaceExprField(&n.X, repl)
		replaceExprField(&n.Y, repl)
	case *syntax.CallExpr:
		replaceExprField(&n.Fun, repl)
		replaceExprSlice(n.ArgList, repl)
	case *syntax.ListExpr:
		replaceExprSlice(n.ElemList, repl)
	case *syntax.ArrayType:
		replaceExprField(&n.Len, repl)
		replaceExprField(&n.Elem, repl)
	case *syntax.SliceType:
		replaceExprField(&n.Elem, repl)
	case *syntax.DotsType:
		replaceExprField(&n.Elem, repl)
	case *syntax.Field:
		replaceExprField(&n.Type, repl)
	case *syntax.MapType:
		replaceExprField(&n.Key, repl)
		replaceExprField(&n.Value, repl)
	case *syntax.ChanType:
		replaceExprField(&n.Elem, repl)
	case *syntax.ExprStmt:
		replaceExprField(&n.X, repl)
	case *syntax.SendStmt:
		replaceExprField(&n.Chan, repl)
		replaceExprField(&n.Value, repl)
	case *syntax.AssignStmt:
		replaceExprField(&n.Lhs, repl)
		replaceExprField(&n.Rhs, repl)
	case *syntax.ReturnStmt:
		replaceExprField(&n.Results, repl)
	case *syntax.IfStmt:
		replaceExprField(&n.Cond, repl)
	case *syntax.ForStmt:
		replaceExprField(&n.Cond, repl)
	case *syntax.SwitchStmt:
		replaceExprField(&n.Tag, repl)
	case *syntax.RangeClause:
		replaceExprField(&n.Lhs, repl)
		replaceExprField(&n.X, repl)
	case *syntax.CaseClause:
		replaceExprField(&n.Cases, repl)
	// LoGOs-specific syntax nodes.
	case *syntax.TryExpr:
		replaceExprField(&n.X, repl)
	case *syntax.SpreadExpr:
		replaceExprField(&n.X, repl)
	case *syntax.InterpExpr:
		replaceExprSlice(n.Exprs, repl)
	case *syntax.OptionType:
		replaceExprField(&n.Elem, repl)
	case *syntax.CoalesceExpr:
		replaceExprField(&n.X, repl)
		replaceExprField(&n.Y, repl)
	case *syntax.OptSelectExpr:
		replaceExprField(&n.X, repl)
	case *syntax.ConstType:
		replaceExprField(&n.Elem, repl)
	case *syntax.ErrdeferStmt:
		replaceExprField(&n.Call, repl)
	case *syntax.YieldStmt:
		replaceExprField(&n.Value, repl)
	case *syntax.ScopeDeferStmt:
		replaceExprField(&n.Call, repl)
	case *syntax.GroupStmt:
		replaceExprField(&n.Ctx, repl)
		replaceExprField(&n.Limit, repl)
	case *syntax.SwitchExpr:
		replaceExprField(&n.Tag, repl)
	case *syntax.ArmClause:
		replaceExprField(&n.Cases, repl)
		replaceExprField(&n.Body, repl)
	case *syntax.AssertedStruct:
		replaceExprSlice(n.Asserts, repl)
	case *syntax.PropertyType:
		replaceExprField(&n.Type, repl)
	case *syntax.FieldDefault:
		replaceExprField(&n.Type, repl)
		replaceExprField(&n.Default, repl)
	case *syntax.ConstForStmt:
		replaceExprField(&n.Range, repl)
	case *syntax.FieldProjExpr:
		replaceExprField(&n.X, repl)
	case *syntax.TupleLit:
		replaceExprSlice(n.Elems, repl)
	case *syntax.LambdaExpr:
		if e, ok := n.Body.(syntax.Expr); ok {
			n.Body = repl(e)
		}
	case *syntax.ConstIfStmt:
		replaceExprField(&n.Cond, repl)
	case *syntax.ConstSwitchStmt:
		replaceExprField(&n.Targ, repl)
		for _, c := range n.Cases {
			for i := range c.Elems {
				replaceExprField(&c.Elems[i].Type, repl)
			}
		}
	}
}

type interpOperand struct {
	kind   types2.LogosInterpKind
	helper string
}

func (fl *fileLower) checkedInterpOperands(e *syntax.InterpExpr) []interpOperand {
	operands := make([]interpOperand, len(e.Exprs))
	for i, op := range e.Exprs {
		t := fl.pkg.info.TypeOf(op)
		kind, ok := types2.LogosInterpKindOf(t)
		if !ok {
			base.Fatalf("logos: interpolation operand at %s has unexpected type %s", op.Pos().String(), t)
		}
		operands[i] = interpOperandOf(t, kind)
	}
	return operands
}

func interpOperandOf(t types2.Type, kind types2.LogosInterpKind) interpOperand {
	operand := interpOperand{kind: kind}
	switch kind {
	case types2.LogosInterpError, types2.LogosInterpStringer:
		operand.helper = interpHelper(t, kind)
	}
	return operand
}

func interpHelper(t types2.Type, kind types2.LogosInterpKind) string {
	helper := "InterpError"
	if kind == types2.LogosInterpStringer {
		helper = "InterpStringer"
	}
	if t == nil {
		return helper
	}
	if c := constAsView(t); c != nil {
		t = c.Elem
	}
	switch types2.Unalias(t).Underlying().(type) {
	case *types2.Interface:
		return helper
	case *types2.Pointer:
		return helper + "Ptr"
	}
	return helper + "Value"
}

type interpNames struct {
	builtin  func(syntax.Pos, string) *syntax.Name
	selector func(syntax.Pos, string, string) *syntax.SelectorExpr
}

func (fl *fileLower) interpSyntax(e *syntax.InterpExpr, operands []interpOperand) syntax.Expr {
	pos := e.Pos()
	names := interpNames{builtin: fl.ctBuiltin, selector: fl.ctPkgSelector}
	stmts := interpBody(e, e.Exprs, operands, names)
	return interpCall(pos, stmts, names.builtin(pos, "string"))
}

func interpConstString(e *syntax.InterpExpr, info *types2.Info) (string, bool) {
	var b strings.Builder
	for i, op := range e.Exprs {
		typ, val := ctDefaultValue(info, op)
		if val == nil || val.Kind() != constant.String {
			return "", false
		}
		if kind, ok := types2.LogosInterpKindOf(typ); !ok || kind != types2.LogosInterpString {
			return "", false
		}
		b.WriteString(e.Parts[i])
		b.WriteString(constant.StringVal(val))
	}
	b.WriteString(e.Parts[len(e.Parts)-1])
	return b.String(), true
}

func (fl *fileLower) lowerInterpExpr(e *syntax.InterpExpr, kinds []types2.LogosInterpKind) (bool, otext) {
	pos := e.Pos()
	start := fl.off(pos)
	end := start + len(e.Raw)
	if s, ok := interpConstString(e, fl.pkg.info); ok {
		text := strconv.Quote(s)
		fl.add(start, end, text)
		fl.stageReplacement(e, litOf(pos, text, syntax.StringLit))
		return false, gen(text)
	}
	if len(kinds) != len(e.Exprs) || len(e.Opens) != len(e.Exprs) || len(e.Closes) != len(e.Exprs) {
		base.Fatalf("logos: interpolation at %s has %d operands but %d kinds, %d opens, %d closes",
			pos.String(), len(e.Exprs), len(kinds), len(e.Opens), len(e.Closes))
	}
	exprs := make([]syntax.Expr, len(e.Exprs))
	operands := make([]interpOperand, len(e.Exprs))
	needRT := false
	fl.interpNeedUnsafe = true
	for i, op := range e.Exprs {
		if native, ok := fl.stagedReplacements[op]; ok {
			op = native
		}
		exprs[i] = op
		operand := interpOperandOf(fl.pkg.info.TypeOf(op), kinds[i])
		operands[i] = operand
		needRT = needRT || interpFixedWidth(operand.kind) != 0 || operand.helper != ""
		fl.interpNeedFmt = fl.interpNeedFmt || operand.helper != ""
	}
	names := interpNames{builtin: nameOf, selector: interpTextSelector}
	stmts := interpBody(e, exprs, operands, names)
	text := fl.interpEjectText(e, stmts, operands, exprs)
	native := interpCall(pos, stmts, nameOf(pos, "string"))
	fl.stageReplacement(e, native)
	if fl.optBodyType == nil {
		fl.optBodyType = make(map[syntax.Expr]types2.Type)
	}
	fl.optBodyType[native] = types2.Typ[types2.String]
	fl.addT(start, end, text)
	return needRT, text
}

func interpTextSelector(pos syntax.Pos, path, name string) *syntax.SelectorExpr {
	var alias string
	switch path {
	case rtImportPath:
		alias = rtAlias
	case "fmt":
		alias = interpFmtPkg
	case "unsafe":
		alias = interpUnsafePkg
	default:
		base.Fatalf("logos: unexpected interpolation import %q", path)
	}
	return selOf(pos, nameOf(pos, alias), name)
}

func (fl *fileLower) interpEjectText(e *syntax.InterpExpr, stmts []syntax.Stmt, operands []interpOperand, exprs []syntax.Expr) otext {
	subs := make([]textSub, 0, len(operands))
	seq, stmt := 0, 0
	for i, operand := range operands {
		bind := stmts[stmt].(*syntax.AssignStmt)
		bind.Rhs = markerText(&subs, &seq, e.Pos(), fl.interpOperandText(e.Opens[i], e.Closes[i]))
		stmt++
		if operand.helper != "" {
			stmt++
		}
	}
	text := cat(gen("func() string {\n"), renderText(stmts, subs), gen("}()"))
	stmt = 0
	for i, operand := range operands {
		stmts[stmt].(*syntax.AssignStmt).Rhs = exprs[i]
		stmt++
		if operand.helper != "" {
			stmt++
		}
	}
	return text
}

func interpValueName(i int) string { return fmt.Sprintf(interpVal, i) }

func interpStringName(i int) string { return fmt.Sprintf(interpStr, i) }

func interpBody(e *syntax.InterpExpr, exprs []syntax.Expr, operands []interpOperand, names interpNames) []syntax.Stmt {
	pos := e.Pos()
	stmts := make([]syntax.Stmt, 0, len(e.Parts)+2*len(operands)+2)
	for i, operand := range operands {
		v := interpValueName(i)
		stmts = append(stmts, defineOf(pos, []syntax.Expr{nameOf(pos, v)}, []syntax.Expr{exprs[i]}))
		if operand.helper == "" {
			continue
		}
		format := names.selector(pos, "fmt", "Sprint")
		helper := names.selector(pos, rtImportPath, operand.helper)
		stmts = append(stmts, defineOf(pos,
			[]syntax.Expr{nameOf(pos, interpStringName(i))},
			[]syntax.Expr{callOf(pos, helper, []syntax.Expr{nameOf(pos, v), format})}))
	}
	bound := interpBound(e, operands, names)
	stmts = append(stmts, defineOf(pos, []syntax.Expr{nameOf(pos, interpBuf)}, []syntax.Expr{
		callOf(pos, names.builtin(pos, "make"), []syntax.Expr{
			at(&syntax.SliceType{Elem: names.builtin(pos, "byte")}, pos),
			litOf(pos, "0", syntax.IntLit),
			bound,
		}),
	}))
	appendBytes := func(arg syntax.Expr) syntax.Stmt {
		call := callOf(pos, names.builtin(pos, "append"), []syntax.Expr{nameOf(pos, interpBuf), arg})
		call.HasDots = true
		return assignOf(pos, []syntax.Expr{nameOf(pos, interpBuf)}, []syntax.Expr{call})
	}
	for i, part := range e.Parts {
		if part != "" {
			stmts = append(stmts, appendBytes(litOf(pos, strconv.Quote(part), syntax.StringLit)))
		}
		if i == len(operands) {
			break
		}
		operand := operands[i]
		switch operand.kind {
		case types2.LogosInterpString, types2.LogosInterpBytes:
			stmts = append(stmts, appendBytes(nameOf(pos, interpValueName(i))))
		case types2.LogosInterpError, types2.LogosInterpStringer:
			stmts = append(stmts, appendBytes(nameOf(pos, interpStringName(i))))
		default:
			stmts = append(stmts, interpAppendScalar(pos, names, operand.kind, nameOf(pos, interpValueName(i))))
		}
	}
	return append(stmts, returnOf(pos, []syntax.Expr{
		callOf(pos, names.selector(pos, "unsafe", "String"), []syntax.Expr{
			callOf(pos, names.selector(pos, "unsafe", "SliceData"), []syntax.Expr{nameOf(pos, interpBuf)}),
			callOf(pos, names.builtin(pos, "len"), []syntax.Expr{nameOf(pos, interpBuf)}),
		}),
	}))
}

func interpBound(e *syntax.InterpExpr, operands []interpOperand, names interpNames) syntax.Expr {
	pos := e.Pos()
	fixed := 0
	for _, part := range e.Parts {
		fixed += len(part)
	}
	var dynamics []syntax.Expr
	for i, operand := range operands {
		if width := interpFixedWidth(operand.kind); width != 0 {
			fixed += width
			continue
		}
		ref := interpValueName(i)
		if operand.helper != "" {
			ref = interpStringName(i)
		}
		dynamics = append(dynamics, callOf(pos, names.builtin(pos, "len"), []syntax.Expr{nameOf(pos, ref)}))
	}
	if len(dynamics) == 0 {
		return litOf(pos, strconv.Itoa(fixed), syntax.IntLit)
	}
	var bound syntax.Expr
	if fixed != 0 {
		bound = litOf(pos, strconv.Itoa(fixed), syntax.IntLit)
	}
	for _, term := range dynamics {
		if bound == nil {
			bound = term
			continue
		}
		bound = at(&syntax.Operation{Op: syntax.Add, X: bound, Y: term}, pos)
	}
	return bound
}

func interpAppendScalar(pos syntax.Pos, names interpNames, kind types2.LogosInterpKind, value syntax.Expr) syntax.Stmt {
	buf := nameOf(pos, interpBuf)
	var helper string
	var args []syntax.Expr
	switch kind {
	case types2.LogosInterpInt:
		helper = "AppendInt"
		args = []syntax.Expr{buf, callOf(pos, names.builtin(pos, "int64"), []syntax.Expr{value}), litOf(pos, "10", syntax.IntLit)}
	case types2.LogosInterpUint:
		helper = "AppendUint"
		args = []syntax.Expr{buf, callOf(pos, names.builtin(pos, "uint64"), []syntax.Expr{value}), litOf(pos, "10", syntax.IntLit)}
	case types2.LogosInterpFloat32, types2.LogosInterpFloat64:
		helper = "AppendFloat"
		bits := "64"
		if kind == types2.LogosInterpFloat32 {
			bits = "32"
		}
		args = []syntax.Expr{
			buf, callOf(pos, names.builtin(pos, "float64"), []syntax.Expr{value}),
			litOf(pos, "'g'", syntax.RuneLit),
			at(&syntax.Operation{Op: syntax.Sub, X: litOf(pos, "1", syntax.IntLit)}, pos),
			litOf(pos, bits, syntax.IntLit),
		}
	case types2.LogosInterpBool:
		helper = "AppendBool"
		// Comparing with untyped true yields an untyped boolean even for
		// defined types, without looking up either bool or true in user scope.
		truth := at(&syntax.Operation{Op: syntax.Eql, X: litOf(pos, "0", syntax.IntLit), Y: litOf(pos, "0", syntax.IntLit)}, pos)
		args = []syntax.Expr{buf, at(&syntax.Operation{Op: syntax.Eql, X: value, Y: at(&syntax.ParenExpr{X: truth}, pos)}, pos)}
	default:
		base.Fatalf("logos: unexpected scalar interpolation kind %d", kind)
	}
	call := callOf(pos, names.selector(pos, rtImportPath, helper), args)
	return assignOf(pos, []syntax.Expr{nameOf(pos, interpBuf)}, []syntax.Expr{call})
}

func interpCall(pos syntax.Pos, stmts []syntax.Stmt, result syntax.Expr) syntax.Expr {
	signature := at(&syntax.FuncType{
		ResultList: []*syntax.Field{at(&syntax.Field{Type: result}, pos)},
	}, pos)
	lit := at(&syntax.FuncLit{Type: signature, Body: blockOf(pos, stmts)}, pos)
	return callOf(pos, lit, nil)
}

func (fl *fileLower) interpOperandText(open, close syntax.Pos) otext {
	text := fl.textOf(span{fl.off(open), fl.off(close) + 1})
	return text.slice(1, len(text.s)-1)
}

func interpUnsafeImport(pos syntax.Pos) *syntax.ImportDecl {
	return at(&syntax.ImportDecl{
		LocalPkgName: nameOf(pos, interpUnsafePkg),
		Path:         litOf(pos, `"unsafe"`, syntax.StringLit),
	}, pos)
}

func interpFmtImport(pos syntax.Pos) *syntax.ImportDecl {
	return at(&syntax.ImportDecl{
		LocalPkgName: nameOf(pos, interpFmtPkg),
		Path:         litOf(pos, `"fmt"`, syntax.StringLit),
	}, pos)
}

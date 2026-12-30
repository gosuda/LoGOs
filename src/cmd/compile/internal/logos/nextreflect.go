// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"go/constant"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

const nextRuleReflect = "reflect-comptime"

type nextReflectEvent struct {
	call          *syntax.CallExpr
	pkg           *types2.PkgName
	netPkgRefDiff map[*types2.PkgName]int
	typeOfArgs    []syntax.Expr
	start         int
	end           int
	trailing      string
	rep           string
	eligible      bool
}

type nextReflectContext struct {
	inFuncCalls         map[*syntax.CallExpr]bool
	blockedMethodCalls  map[*syntax.CallExpr]bool
	exprStmtCalls       map[*syntax.CallExpr]bool
	goDeferCalls        map[*syntax.CallExpr]bool
	layoutPosCalls      map[*syntax.CallExpr]bool
	unsafeNumericCalls  map[*syntax.CallExpr]bool
	constSensitiveCalls map[*syntax.CallExpr]bool
	sigVars             map[*types2.Var]bool
	totalVarUses        map[*types2.Var]int
	unknownTypeCache    map[types2.Type]bool
}

func nextTypeAndValueConst(info *types2.Info, e syntax.Expr) (constant.Value, bool) {
	if info == nil || e == nil {
		return nil, false
	}
	if info.Types != nil {
		if tv, ok := info.Types[e]; ok && tv.Value != nil {
			return tv.Value, true
		}
	}
	if tv := e.GetTypeInfo(); tv.Value != nil {
		return tv.Value, true
	}
	return nil, false
}

func nextTypeAndValueIsType(info *types2.Info, e syntax.Expr) bool {
	if info == nil || e == nil {
		return false
	}
	if info.Types != nil {
		if tv, ok := info.Types[e]; ok {
			return tv.IsType()
		}
	}
	return e.GetTypeInfo().IsType()
}

func buildNextReflectContext(f *syntax.File, info *types2.Info) nextReflectContext {
	ctx := nextReflectContext{
		inFuncCalls:         make(map[*syntax.CallExpr]bool),
		blockedMethodCalls:  make(map[*syntax.CallExpr]bool),
		exprStmtCalls:       make(map[*syntax.CallExpr]bool),
		goDeferCalls:        make(map[*syntax.CallExpr]bool),
		layoutPosCalls:      make(map[*syntax.CallExpr]bool),
		unsafeNumericCalls:  make(map[*syntax.CallExpr]bool),
		constSensitiveCalls: make(map[*syntax.CallExpr]bool),
		sigVars:             make(map[*types2.Var]bool),
		totalVarUses:        make(map[*types2.Var]int),
		unknownTypeCache:    make(map[types2.Type]bool),
	}
	noteSig := func(sig *types2.Signature) {
		if sig == nil {
			return
		}
		if recv := sig.Recv(); recv != nil {
			ctx.sigVars[recv] = true
		}
		for i := range sig.Params().Len() {
			ctx.sigVars[sig.Params().At(i)] = true
		}
		for i := range sig.Results().Len() {
			ctx.sigVars[sig.Results().At(i)] = true
		}
	}
	fileScope := info.Scopes[f]
	for _, decl := range f.DeclList {
		fn, ok := decl.(*syntax.FuncDecl)
		if !ok {
			continue
		}
		var sig *types2.Signature
		if obj, ok := info.Defs[fn.Name].(*types2.Func); ok && obj != nil {
			sig, _ = obj.Type().(*types2.Signature)
			noteSig(sig)
		}
		if fn.Body == nil {
			continue
		}
		blockedMethod := fn.Recv != nil && sig != nil &&
			(sig.RecvTypeParams().Len() > 0 || sig.TypeParams().Len() > 0) &&
			!types2.LogosUsesComptime(fn, fileScope)
		syntax.Inspect(fn.Body, func(n syntax.Node) bool {
			if call, ok := n.(*syntax.CallExpr); ok {
				ctx.inFuncCalls[call] = true
				if blockedMethod {
					ctx.blockedMethodCalls[call] = true
				}
			}
			return true
		})
	}
	syntax.Inspect(f, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.FuncLit:
			if sig, ok := info.TypeOf(n).(*types2.Signature); ok {
				noteSig(sig)
			}
		case *syntax.ExprStmt:
			if call, ok := n.X.(*syntax.CallExpr); ok {
				ctx.exprStmtCalls[call] = true
			}
		case *syntax.CallStmt:
			if call, ok := unwrapParen(n.Call).(*syntax.CallExpr); ok {
				ctx.goDeferCalls[call] = true
			}
		case *syntax.Name:
			if v, ok := info.Uses[n].(*types2.Var); ok && v != nil {
				ctx.totalVarUses[v]++
			}
		}
		return true
	})
	var markLayoutPos func(syntax.Node, bool)
	markLayoutPos = func(root syntax.Node, active bool) {
		if root == nil {
			return
		}
		syntax.Inspect(root, func(cur syntax.Node) bool {
			if cur == nil {
				return false
			}
			if active {
				if call, ok := cur.(*syntax.CallExpr); ok {
					ctx.layoutPosCalls[call] = true
				}
				return true
			}
			switch st := cur.(type) {
			case *syntax.ConstForStmt:
				markLayoutPos(st.Range, true)
				markLayoutPos(st.Body, true)
				return false
			case *syntax.ConstIfStmt:
				markLayoutPos(st.Cond, true)
				markLayoutPos(st.Then, false)
				markLayoutPos(st.Else, false)
				return false
			}
			return true
		})
	}
	for _, decl := range f.DeclList {
		fn, ok := decl.(*syntax.FuncDecl)
		if !ok {
			continue
		}
		if len(fn.TParamList) > 0 {
			markLayoutPos(fn, true)
		} else if fn.Body != nil {
			markLayoutPos(fn.Body, false)
		}
	}
	markNextUnsafeNumericCalls(f, info, ctx.unsafeNumericCalls)
	markNextConstSensitiveCalls(f, info, ctx.unsafeNumericCalls, ctx.constSensitiveCalls)
	return ctx
}

func markNextConstSensitiveCalls(root syntax.Node, info *types2.Info, unsafeNumeric, out map[*syntax.CallExpr]bool) {
	markSubtree := func(n syntax.Node) {
		if n == nil {
			return
		}
		syntax.Inspect(n, func(cur syntax.Node) bool {
			if cur == nil {
				return false
			}
			if _, isFuncLit := cur.(*syntax.FuncLit); isFuncLit {
				return false
			}
			if call, ok := cur.(*syntax.CallExpr); ok {
				out[call] = true
			}
			return true
		})
	}
	peelUnder := func(t types2.Type) types2.Type {
		for t != nil {
			switch u := types2.Unalias(t).Underlying().(type) {
			case *types2.ConstView:
				t = u.Elem
			case *types2.ReadonlyDescendants:
				t = u.Elem
			case *types2.Option:
				if types2.LogosOptionIsBare(u.Elem) {
					t = u.Elem
					continue
				}
				return u
			default:
				return u
			}
		}
		return nil
	}
	isTypeParamType := func(t types2.Type) bool {
		for t != nil {
			switch u := types2.Unalias(t).(type) {
			case *types2.ConstView:
				t = u.Elem
			case *types2.ReadonlyDescendants:
				t = u.Elem
			case *types2.TypeParam:
				return true
			default:
				return false
			}
		}
		return false
	}
	isStringExpr := func(e syntax.Expr) bool {
		if info == nil || e == nil {
			return false
		}
		t := info.TypeOf(e)
		if t == nil {
			return false
		}
		if isTypeParamType(t) {
			return true
		}
		b, ok := peelUnder(t).(*types2.Basic)
		return ok && b.Info()&types2.IsString != 0
	}
	isArrayOrPtrToArrayExpr := func(e syntax.Expr) bool {
		if info == nil || e == nil {
			return false
		}
		t := info.TypeOf(e)
		if t == nil {
			return false
		}
		if isTypeParamType(t) {
			return true
		}
		u := peelUnder(t)
		if p, ok := u.(*types2.Pointer); ok {
			if isTypeParamType(p.Elem()) {
				return true
			}
			u = peelUnder(p.Elem())
		}
		_, ok := u.(*types2.Array)
		return ok
	}
	isNonMethodSetIfaceExpr := func(e syntax.Expr) bool {
		if info == nil || e == nil {
			return false
		}
		t := info.TypeOf(e)
		if t == nil {
			return false
		}
		iface, ok := t.Underlying().(*types2.Interface)
		return ok && !iface.IsMethodSet()
	}
	syntax.Inspect(root, func(n syntax.Node) bool {
		switch s := n.(type) {
		case *syntax.SwitchStmt:
			if _, isTypeSwitch := s.Tag.(*syntax.TypeSwitchGuard); !isTypeSwitch {
				for _, clause := range s.Body {
					if clause != nil && clause.Cases != nil {
						markSubtree(clause.Cases)
					}
				}
			}
		case *syntax.CompositeLit:
			if info != nil {
				if t := info.TypeOf(s); t != nil {
					if _, isMap := t.Underlying().(*types2.Map); isMap {
						for _, elem := range s.ElemList {
							if kv, ok := elem.(*syntax.KeyValueExpr); ok && kv.Key != nil {
								markSubtree(kv.Key)
							}
						}
					}
				}
			}
		case *syntax.IndexExpr:
			if !nextTypeAndValueIsType(info, s.X) && isStringExpr(s.X) {
				markSubtree(s.X)
			}
		case *syntax.SliceExpr:
			if isStringExpr(s.X) {
				markSubtree(s.X)
			}
		case *syntax.Operation:
			if s.Y != nil && (s.Op == syntax.Eql || s.Op == syntax.Neq) {
				if isNonMethodSetIfaceExpr(s.X) {
					markSubtree(s.Y)
				}
				if isNonMethodSetIfaceExpr(s.Y) {
					markSubtree(s.X)
				}
			}
		case *syntax.CallExpr:
			if len(s.ArgList) == 1 && !s.HasDots && info != nil {
				if id, ok := unwrapParen(s.Fun).(*syntax.Name); ok {
					if b, ok := info.Uses[id].(*types2.Builtin); ok {
						switch b.Name() {
						case "len":
							if isArrayOrPtrToArrayExpr(s.ArgList[0]) || (unsafeNumeric[s] && isStringExpr(s.ArgList[0])) {
								markSubtree(s.ArgList[0])
							}
						case "cap":
							if isArrayOrPtrToArrayExpr(s.ArgList[0]) {
								markSubtree(s.ArgList[0])
							}
						}
					}
				}
			}
		}
		return true
	})
}

func nextConversionSafeForNumericConst(dst types2.Type) bool {
	if dst == nil {
		return false
	}
	switch u := dst.Underlying().(type) {
	case *types2.Interface:
		return true
	case *types2.Basic:
		return u.Info()&(types2.IsFloat|types2.IsComplex) != 0
	}
	return false
}

func markNextUnsafeNumericCalls(root syntax.Node, info *types2.Info, out map[*syntax.CallExpr]bool) {
	var walk func(syntax.Node, bool)
	walk = func(n syntax.Node, unsafe bool) {
		if n == nil {
			return
		}
		switch e := n.(type) {
		case *syntax.ParenExpr:
			walk(e.X, unsafe)
			return
		case *syntax.Operation:
			if e.Y == nil {
				switch e.Op {
				case syntax.Sub, syntax.Xor:
					walk(e.X, true)
				case syntax.Add:
					walk(e.X, unsafe)
				default:
					walk(e.X, false)
				}
				return
			}
			switch e.Op {
			case syntax.Shl, syntax.Shr, syntax.Add, syntax.Sub, syntax.Mul:
				walk(e.X, true)
				walk(e.Y, true)
			case syntax.And, syntax.Or, syntax.Xor, syntax.AndNot:
				walk(e.X, unsafe)
				walk(e.Y, unsafe)
			case syntax.Div, syntax.Rem:
				lhsUnsafe := unsafe
				if val, ok := nextTypeAndValueConst(info, e.Y); ok {
					iv := constant.ToInt(val)
					if iv.Kind() != constant.Int || constant.Sign(iv) <= 0 {
						lhsUnsafe = true
					}
				}
				walk(e.X, lhsUnsafe)
				walk(e.Y, true)
			default:
				walk(e.X, false)
				walk(e.Y, false)
			}
			return
		case *syntax.CallExpr:
			if unsafe {
				out[e] = true
			}
			if len(e.ArgList) == 1 && !e.HasDots && nextTypeAndValueIsType(info, e.Fun) {
				walk(e.Fun, false)
				walk(e.ArgList[0], unsafe || !nextConversionSafeForNumericConst(info.TypeOf(e)))
				return
			}
			argUnsafe := false
			if unsafe && !e.HasDots && info != nil {
				if id, ok := unwrapParen(e.Fun).(*syntax.Name); ok {
					if b, ok := info.Uses[id].(*types2.Builtin); ok && (b.Name() == "min" || b.Name() == "max") {
						argUnsafe = true
					}
				}
			}
			walk(e.Fun, false)
			for _, arg := range e.ArgList {
				walk(arg, argUnsafe)
			}
			return
		case *syntax.IndexExpr:
			walk(e.X, false)
			walk(e.Index, !nextTypeAndValueIsType(info, e.X))
			return
		case *syntax.SliceExpr:
			walk(e.X, false)
			for _, idx := range e.Index {
				walk(idx, true)
			}
			return
		}
		syntax.Inspect(n, func(cur syntax.Node) bool {
			if cur == nil || cur == n {
				return true
			}
			switch cur.(type) {
			case *syntax.ParenExpr, *syntax.Operation, *syntax.CallExpr, *syntax.IndexExpr, *syntax.SliceExpr:
				walk(cur, false)
				return false
			}
			return true
		})
	}
	walk(root, false)
}

func (ctx *nextReflectContext) isBlockLocalVar(v *types2.Var) bool {
	if v == nil || v.IsField() || ctx.sigVars[v] {
		return false
	}
	if pkg := v.Pkg(); pkg != nil && v.Parent() == pkg.Scope() {
		return false
	}
	return v.Parent() != nil
}

func nextAddPkgRefs(info *types2.Info, root syntax.Node, pkgs map[*types2.PkgName]*syntax.ImportDecl, dst map[*types2.PkgName]int) {
	if info == nil || root == nil || len(pkgs) == 0 || dst == nil {
		return
	}
	syntax.Inspect(root, func(cur syntax.Node) bool {
		if id, ok := cur.(*syntax.Name); ok {
			if pn, ok := info.Uses[id].(*types2.PkgName); ok && pkgs[pn] != nil {
				dst[pn]++
			}
		}
		return true
	})
}

func nextNetPkgRefDiff(info *types2.Info, call syntax.Node, pkgs map[*types2.PkgName]*syntax.ImportDecl, kept ...map[*types2.PkgName]int) map[*types2.PkgName]int {
	diff := make(map[*types2.PkgName]int, len(pkgs))
	nextAddPkgRefs(info, call, pkgs, diff)
	for _, k := range kept {
		for pn, n := range k {
			if pkgs[pn] != nil {
				diff[pn] -= n
			}
		}
	}
	return diff
}

func (s *nextScan) reflectImportSpecSpan(imp *syntax.ImportDecl) (int, int, bool) {
	if imp == nil || imp.Path == nil {
		return 0, 0, false
	}
	specPos := imp.Path.Pos()
	if imp.LocalPkgName != nil {
		specPos = imp.LocalPkgName.Pos()
	}
	start, errS := offsetOf(s.starts, len(s.src), specPos)
	end, okE := s.endOf(imp.Path)
	if errS != nil || !okE || start >= end {
		return 0, 0, false
	}
	return start, end, true
}

func (s *nextScan) reflectFile(f *syntax.File) {
	if s.info == nil {
		return
	}
	var reflectImps []*syntax.ImportDecl
	reflectPkgs := make(map[*types2.PkgName]*syntax.ImportDecl)
	allFilePkgs := make(map[*types2.PkgName]*syntax.ImportDecl)
	comptimeQual := ""
	var comptimePkg *types2.PkgName
	for _, decl := range f.DeclList {
		imp, ok := decl.(*syntax.ImportDecl)
		if !ok || imp.Path == nil {
			continue
		}
		pn := s.info.PkgNameOf(imp)
		if pn == nil || pn.Imported() == nil {
			continue
		}
		if pn.Name() != "." && pn.Name() != "_" {
			allFilePkgs[pn] = imp
		}
		switch pn.Imported().Path() {
		case "reflect":
			if pn.Name() != "." && pn.Name() != "_" {
				reflectPkgs[pn] = imp
				reflectImps = append(reflectImps, imp)
			}
		case "comptime":
			if pn.Name() != "." && pn.Name() != "_" && comptimePkg == nil {
				comptimeQual = pn.Name()
				comptimePkg = pn
			}
		}
	}
	if len(reflectPkgs) == 0 {
		return
	}
	qual := comptimeQual
	if qual == "" {
		qual = "comptime"
	}

	var existingSpans [][2]int
	posBase := f.Pos().Base()
	for _, ed := range s.edits {
		es, err1 := offsetOf(s.starts, len(s.src), syntax.MakePos(posBase, uint(ed.StartLine), uint(ed.StartCol)))
		ee, err2 := offsetOf(s.starts, len(s.src), syntax.MakePos(posBase, uint(ed.EndLine), uint(ed.EndCol)))
		if err1 == nil && err2 == nil {
			existingSpans = append(existingSpans, [2]int{es, ee})
		}
	}
	overlapsExisting := func(start, end int) bool {
		for _, sp := range existingSpans {
			if start < sp[1] && sp[0] < end {
				return true
			}
		}
		return false
	}

	rctx := buildNextReflectContext(f, s.info)
	var events []nextReflectEvent
	rewrittenPkgRefs := make(map[*types2.PkgName]int)
	var visit func(syntax.Node) bool
	visit = func(n syntax.Node) bool {
		call, ok := n.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if cs, okS := s.startOf(call); okS {
			if ce, okE := s.endOf(call); okE && overlapsExisting(cs, ce) {
				return false
			}
		}
		if ev, ok := s.matchReflectQueryCall(f, call, reflectPkgs, allFilePkgs, qual, &rctx); ok {
			events = append(events, ev)
			if ev.eligible {
				for pn, d := range ev.netPkgRefDiff {
					rewrittenPkgRefs[pn] += d
				}
				return false
			}
			return true
		}
		if pkg := s.directReflectEntryPkg(call, reflectPkgs); pkg != nil {
			events = append(events, nextReflectEvent{call: call, pkg: pkg})
		}
		return true
	}
	syntax.Inspect(f, visit)
	if len(events) == 0 {
		return
	}

	// Ensure removing reflect.TypeOf(arg) / ValueOf(arg) operands across the
	// batch never strands a block-local variable with zero remaining uses.
	candidateLocalUses := make(map[*types2.Var]int)
	for i := range events {
		if !events[i].eligible || len(events[i].typeOfArgs) == 0 {
			continue
		}
		for _, arg := range events[i].typeOfArgs {
			syntax.Inspect(arg, func(n syntax.Node) bool {
				if id, ok := n.(*syntax.Name); ok {
					if v, ok := s.info.Uses[id].(*types2.Var); ok && rctx.isBlockLocalVar(v) {
						candidateLocalUses[v]++
					}
				}
				return true
			})
		}
	}
	for i := range events {
		if !events[i].eligible || len(events[i].typeOfArgs) == 0 {
			continue
		}
		strandsLocal := false
		for _, arg := range events[i].typeOfArgs {
			syntax.Inspect(arg, func(n syntax.Node) bool {
				if id, ok := n.(*syntax.Name); ok {
					if v, ok := s.info.Uses[id].(*types2.Var); ok && rctx.isBlockLocalVar(v) {
						if candidateLocalUses[v] >= rctx.totalVarUses[v] {
							strandsLocal = true
							return false
						}
					}
				}
				return !strandsLocal
			})
			if strandsLocal {
				break
			}
		}
		if strandsLocal {
			events[i].eligible = false
			for pn, d := range events[i].netPkgRefDiff {
				rewrittenPkgRefs[pn] -= d
			}
		}
	}

	totalPkgRefs := make(map[*types2.PkgName]int)
	syntax.Inspect(f, func(n syntax.Node) bool {
		id, ok := n.(*syntax.Name)
		if !ok {
			return true
		}
		if pn, ok := s.info.Uses[id].(*types2.PkgName); ok && allFilePkgs[pn] != nil {
			totalPkgRefs[pn]++
		}
		return true
	})

	removableReflect := make(map[*types2.PkgName]bool, len(reflectImps))
	for idx, imp := range reflectImps {
		pn := s.info.PkgNameOf(imp)
		if pn == nil {
			continue
		}
		start, end, ok := s.reflectImportSpecSpan(imp)
		if !ok {
			continue
		}
		if _, _, okRm := s.unusedImportRemoveSpan(imp, start, end); okRm {
			removableReflect[pn] = true
		} else if comptimePkg == nil && idx == 0 && len(reflectImps) == 1 {
			removableReflect[pn] = true
		}
	}
	isProtectedImport := func(pn *types2.PkgName) bool {
		return pn == comptimePkg || removableReflect[pn]
	}

	// Ensure discarding type or expression operands across the batch never
	// strands an import declaration that cannot be swapped or removed.
	for {
		candidateOtherDiff := make(map[*types2.PkgName]int)
		for i := range events {
			if !events[i].eligible {
				continue
			}
			for pn, d := range events[i].netPkgRefDiff {
				if !isProtectedImport(pn) {
					candidateOtherDiff[pn] += d
				}
			}
		}
		changed := false
		for i := range events {
			if !events[i].eligible {
				continue
			}
			strandsImport := false
			for pn, d := range events[i].netPkgRefDiff {
				if d <= 0 || isProtectedImport(pn) {
					continue
				}
				if totalPkgRefs[pn] > 0 && candidateOtherDiff[pn] >= totalPkgRefs[pn] {
					strandsImport = true
					break
				}
			}
			if strandsImport {
				events[i].eligible = false
				for pn, d := range events[i].netPkgRefDiff {
					rewrittenPkgRefs[pn] -= d
					if !isProtectedImport(pn) {
						candidateOtherDiff[pn] -= d
					}
				}
				changed = true
			}
		}
		if !changed {
			break
		}
	}

	anyEligible := false
	type fallbackKey struct {
		start int
		end   int
	}
	seenFallbacks := make(map[fallbackKey]bool)
	for _, ev := range events {
		if !ev.eligible {
			key := fallbackKey{start: int(ev.call.Pos().Line()), end: int(syntax.EndPos(ev.call).Line())}
			if seenFallbacks[key] {
				continue
			}
			seenFallbacks[key] = true
			s.tasks = append(s.tasks, NextTask{
				Category:    "ai-patch",
				Rule:        nextRuleReflect,
				StartLine:   key.start,
				EndLine:     key.end,
				Instruction: "replace dynamic reflect inspection with comptime intrinsics (const for over comptime.Fields[T](), const if predicates, or const switch) where types are known at compile time",
			})
			continue
		}
		anyEligible = true
		s.emitEdit(nextRuleReflect, ev.start, ev.end, ev.rep+ev.trailing)
	}
	if !anyEligible {
		return
	}

	swapped := false
	var keepImp *syntax.ImportDecl
	for _, imp := range reflectImps {
		pn := s.info.PkgNameOf(imp)
		if pn == nil {
			continue
		}
		if keepImp == nil {
			keepImp = imp
		}
		start, end, ok := s.reflectImportSpecSpan(imp)
		if !ok {
			continue
		}
		allReflectRewritten := totalPkgRefs[pn] > 0 && rewrittenPkgRefs[pn] >= totalPkgRefs[pn]
		if !allReflectRewritten {
			continue
		}
		if comptimePkg == nil && !swapped {
			s.emitEdit(nextRuleReflect, start, end, `"comptime"`)
			swapped = true
			continue
		}
		if rmStart, rmEnd, okRm := s.unusedImportRemoveSpan(imp, start, end); okRm {
			s.emitEdit(nextRuleReflect, rmStart, rmEnd, "")
		}
	}
	if comptimePkg == nil && !swapped && keepImp != nil {
		start, end, ok := s.reflectImportSpecSpan(keepImp)
		if !ok {
			return
		}
		origSpec := strings.TrimSpace(string(s.src[start:end]))
		if keepImp.Group != nil {
			s.emitEdit(nextRuleReflect, start, end, "\"comptime\"\n\t"+origSpec)
		} else if kwStart := s.importKeywordStart(start); kwStart >= 0 {
			s.emitEdit(nextRuleReflect, kwStart, end, "import (\n\t\"comptime\"\n\t"+origSpec+"\n)")
		}
	}
}

func (s *nextScan) unusedImportRemoveSpan(imp *syntax.ImportDecl, specStart, specEnd int) (int, int, bool) {
	if imp.Group == nil {
		kwStart := s.importKeywordStart(specStart)
		if kwStart < 0 {
			return 0, 0, false
		}
		rmStart := kwStart
		for rmStart > 0 && (s.src[rmStart-1] == ' ' || s.src[rmStart-1] == '\t') {
			rmStart--
		}
		rmEnd := specEnd
		for rmEnd < len(s.src) && (s.src[rmEnd] == ' ' || s.src[rmEnd] == '\t' || s.src[rmEnd] == ';') {
			rmEnd++
		}
		if rmEnd < len(s.src) && s.src[rmEnd] == '\r' {
			rmEnd++
		}
		if rmEnd < len(s.src) && s.src[rmEnd] == '\n' {
			rmEnd++
		}
		return rmStart, rmEnd, true
	}
	lineStart := specStart
	for lineStart > 0 && (s.src[lineStart-1] == ' ' || s.src[lineStart-1] == '\t') {
		lineStart--
	}
	if lineStart == 0 || s.src[lineStart-1] != '\n' {
		return 0, 0, false
	}
	lineEnd := specEnd
	for lineEnd < len(s.src) && (s.src[lineEnd] == ' ' || s.src[lineEnd] == '\t' || s.src[lineEnd] == ';') {
		lineEnd++
	}
	if lineEnd < len(s.src) && s.src[lineEnd] == '\r' {
		lineEnd++
	}
	if lineEnd >= len(s.src) || s.src[lineEnd] != '\n' {
		return 0, 0, false
	}
	return lineStart, lineEnd + 1, true
}

func (s *nextScan) importKeywordStart(specStart int) int {
	prefix := string(s.src[:specStart])
	idx := strings.LastIndex(prefix, "import")
	if idx < 0 {
		return -1
	}
	if strings.TrimSpace(prefix[idx+len("import"):]) != "" {
		return -1
	}
	return idx
}

func (s *nextScan) directReflectEntryPkg(call *syntax.CallExpr, pkgs map[*types2.PkgName]*syntax.ImportDecl) *types2.PkgName {
	fun := unwrapParen(call.Fun)
	if idx, ok := fun.(*syntax.IndexExpr); ok {
		fun = unwrapParen(idx.X)
	}
	sel, ok := fun.(*syntax.SelectorExpr)
	if !ok {
		return nil
	}
	switch sel.Sel.Value {
	case "TypeOf", "TypeFor", "ValueOf", "DeepEqual", "New", "Zero",
		"PointerTo", "PtrTo", "SliceOf", "ArrayOf", "MapOf", "ChanOf", "Indirect":
	default:
		return nil
	}
	qn, ok := sel.X.(*syntax.Name)
	if !ok {
		return nil
	}
	pn, ok := s.info.Uses[qn].(*types2.PkgName)
	if !ok || pkgs[pn] == nil {
		return nil
	}
	return pn
}

func (s *nextScan) matchReflectQueryCall(f *syntax.File, call *syntax.CallExpr, pkgs, allFilePkgs map[*types2.PkgName]*syntax.ImportDecl, qual string, rctx *nextReflectContext) (nextReflectEvent, bool) {
	var zero nextReflectEvent
	if call.HasDots {
		return zero, false
	}
	sel, ok := unwrapParen(call.Fun).(*syntax.SelectorExpr)
	if !ok || sel.Sel == nil {
		return zero, false
	}

	// 1-argument relational queries: Implements(u), AssignableTo(u), ConvertibleTo(u).
	if len(call.ArgList) == 1 {
		switch sel.Sel.Value {
		case "Implements", "AssignableTo", "ConvertibleTo":
		default:
			return zero, false
		}
		rcall, ok := unwrapParen(sel.X).(*syntax.CallExpr)
		if !ok || rcall.HasDots {
			return zero, false
		}
		acall, ok := unwrapParen(call.ArgList[0]).(*syntax.CallExpr)
		if !ok || acall.HasDots {
			return zero, false
		}
		pkg1, t1Text, t1Type, args1, kept1, ok1 := s.extractStaticReflectTarget(f, rcall, pkgs, allFilePkgs, rctx)
		pkg2, t2Text, t2Type, args2, kept2, ok2 := s.extractStaticReflectTarget(f, acall, pkgs, allFilePkgs, rctx)
		if !ok1 || !ok2 || pkg1 != pkg2 {
			return zero, false
		}
		if rctx.blockedMethodCalls[call] || rctx.goDeferCalls[call] || rctx.constSensitiveCalls[call] {
			return nextReflectEvent{call: call, pkg: pkg1}, true
		}
		if s.nameShadowedAt(f, call.Pos(), qual) {
			return nextReflectEvent{call: call, pkg: pkg1}, true
		}
		if !types2.LogosComptimeMetaValid2(sel.Sel.Value, t1Type, t2Type, rctx.unknownTypeCache) {
			return nextReflectEvent{call: call, pkg: pkg1}, true
		}
		start, okS := s.startOf(call)
		end, okE := s.endOf(call)
		if !okS || !okE {
			return zero, false
		}
		trailing, blocked := scanComments(s.src, start, end, end)
		if blocked {
			return nextReflectEvent{call: call, pkg: pkg1}, true
		}
		rep := qual + "." + sel.Sel.Value + "[" + t1Text + ", " + t2Text + "]()"
		if rctx.exprStmtCalls[call] {
			rep = "_ = " + rep
		}
		var typeOfArgs []syntax.Expr
		typeOfArgs = append(typeOfArgs, args1...)
		typeOfArgs = append(typeOfArgs, args2...)
		return nextReflectEvent{
			call:          call,
			pkg:           pkg1,
			netPkgRefDiff: nextNetPkgRefDiff(s.info, call, allFilePkgs, kept1, kept2),
			typeOfArgs:    typeOfArgs,
			start:         start,
			end:           end,
			trailing:      trailing,
			rep:           rep,
			eligible:      true,
		}, true
	}

	if len(call.ArgList) != 0 {
		return zero, false
	}

	// Chained recv.Kind().String() -> comptime.KindString[T]().
	if sel.Sel.Value == "String" {
		if kcall, ok := unwrapParen(sel.X).(*syntax.CallExpr); ok && len(kcall.ArgList) == 0 && !kcall.HasDots {
			if ksel, ok := unwrapParen(kcall.Fun).(*syntax.SelectorExpr); ok && ksel.Sel != nil && ksel.Sel.Value == "Kind" {
				if rcall, ok := unwrapParen(ksel.X).(*syntax.CallExpr); ok && !rcall.HasDots {
					if pkg, targText, targType, typeOfArgs, kept, ok := s.extractStaticReflectTarget(f, rcall, pkgs, allFilePkgs, rctx); ok {
						if rctx.blockedMethodCalls[call] || rctx.goDeferCalls[call] || rctx.constSensitiveCalls[call] || s.nameShadowedAt(f, call.Pos(), qual) {
							return nextReflectEvent{call: call, pkg: pkg}, true
						}
						if !types2.LogosComptimeMetaValid("KindString", targType, rctx.unknownTypeCache) {
							return nextReflectEvent{call: call, pkg: pkg}, true
						}
						start, okS := s.startOf(call)
						end, okE := s.endOf(call)
						if !okS || !okE {
							return zero, false
						}
						trailing, blocked := scanComments(s.src, start, end, end)
						if blocked {
							return nextReflectEvent{call: call, pkg: pkg}, true
						}
						rep := qual + ".KindString[" + targText + "]()"
						if rctx.exprStmtCalls[call] {
							rep = "_ = " + rep
						}
						return nextReflectEvent{
							call:          call,
							pkg:           pkg,
							netPkgRefDiff: nextNetPkgRefDiff(s.info, call, allFilePkgs, kept),
							typeOfArgs:    typeOfArgs,
							start:         start,
							end:           end,
							trailing:      trailing,
							rep:           rep,
							eligible:      true,
						}, true
					}
				}
			}
		}
	}

	comptimeFn := ""
	isMeta := false
	needArray := false
	needBitsLayoutCheck := false
	wrapUintptr := false
	wrapInt := false
	switch sel.Sel.Value {
	case "Name":
		comptimeFn = "TypeName"
		isMeta = true
	case "String":
		comptimeFn = "TypeString"
		isMeta = true
	case "PkgPath":
		comptimeFn = "PkgPath"
		isMeta = true
	case "Comparable":
		comptimeFn = "Comparable"
		isMeta = true
	case "NumField":
		comptimeFn = "NumField"
		isMeta = true
		wrapInt = true
	case "Bits":
		comptimeFn = "Bits"
		isMeta = true
		needBitsLayoutCheck = true
		wrapInt = true
	case "Size":
		if !rctx.layoutPosCalls[call] {
			return zero, false
		}
		comptimeFn = "SizeOf"
		wrapUintptr = true
	case "Align", "FieldAlign":
		if !rctx.layoutPosCalls[call] {
			return zero, false
		}
		comptimeFn = "AlignOf"
		wrapInt = true
	case "Len":
		if !rctx.layoutPosCalls[call] {
			return zero, false
		}
		comptimeFn = "Len"
		needArray = true
		wrapInt = true
	default:
		return zero, false
	}
	rcall, ok := unwrapParen(sel.X).(*syntax.CallExpr)
	if !ok || rcall.HasDots {
		return zero, false
	}
	pkg, targText, targType, typeOfArgs, kept, ok := s.extractStaticReflectTarget(f, rcall, pkgs, allFilePkgs, rctx)
	if !ok {
		return zero, false
	}
	if rctx.blockedMethodCalls[call] || rctx.goDeferCalls[call] || rctx.constSensitiveCalls[call] {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if (wrapInt || wrapUintptr) && rctx.unsafeNumericCalls[call] {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if s.nameShadowedAt(f, call.Pos(), qual) {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if wrapUintptr && s.nameShadowedAt(f, call.Pos(), "uintptr") {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if wrapInt && s.nameShadowedAt(f, call.Pos(), "int") {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if isMeta && !types2.LogosComptimeMetaValid(comptimeFn, targType, rctx.unknownTypeCache) {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if needBitsLayoutCheck && !types2.LogosComptimeBitsIsFixedWidth(targType) && !rctx.layoutPosCalls[call] {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if needArray {
		if _, isArr := targType.Underlying().(*types2.Array); !isArr {
			return nextReflectEvent{call: call, pkg: pkg}, true
		}
	}
	start, okS := s.startOf(call)
	end, okE := s.endOf(call)
	if !okS || !okE {
		return zero, false
	}
	trailing, blocked := scanComments(s.src, start, end, end)
	if blocked {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	rep := qual + "." + comptimeFn + "[" + targText + "]()"
	if wrapUintptr {
		rep = "uintptr(" + rep + ")"
	} else if wrapInt {
		rep = "int(" + rep + ")"
	}
	if rctx.exprStmtCalls[call] {
		rep = "_ = " + rep
	}
	return nextReflectEvent{
		call:          call,
		pkg:           pkg,
		netPkgRefDiff: nextNetPkgRefDiff(s.info, call, allFilePkgs, kept),
		typeOfArgs:    typeOfArgs,
		start:         start,
		end:           end,
		trailing:      trailing,
		rep:           rep,
		eligible:      true,
	}, true
}

func (s *nextScan) extractStaticReflectTarget(f *syntax.File, rcall *syntax.CallExpr, pkgs, allFilePkgs map[*types2.PkgName]*syntax.ImportDecl, rctx *nextReflectContext) (*types2.PkgName, string, types2.Type, []syntax.Expr, map[*types2.PkgName]int, bool) {
	if rcall == nil || rcall.HasDots {
		return nil, "", nil, nil, nil, false
	}
	// Case 1: reflect.TypeFor[T]()
	if idx, ok := unwrapParen(rcall.Fun).(*syntax.IndexExpr); ok && len(rcall.ArgList) == 0 {
		sel, ok := unwrapParen(idx.X).(*syntax.SelectorExpr)
		if !ok || sel.Sel == nil || sel.Sel.Value != "TypeFor" {
			return nil, "", nil, nil, nil, false
		}
		qn, ok := sel.X.(*syntax.Name)
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		pn, ok := s.info.Uses[qn].(*types2.PkgName)
		if !ok || pkgs[pn] == nil {
			return nil, "", nil, nil, nil, false
		}
		targs := syntax.UnpackListExpr(idx.Index)
		if len(targs) != 1 {
			return nil, "", nil, nil, nil, false
		}
		targType := s.info.TypeOf(targs[0])
		if targType == nil {
			return nil, "", nil, nil, nil, false
		}
		var kept map[*types2.PkgName]int
		targText, okT := s.nextTypeForArgText(idx)
		if okT {
			kept = make(map[*types2.PkgName]int)
			nextAddPkgRefs(s.info, targs[0], allFilePkgs, kept)
		} else {
			spelled, spKept, okS := s.spellNextTypeWithRefs(f, rcall.Pos(), targType)
			if !okS {
				return nil, "", nil, nil, nil, false
			}
			targText = spelled
			kept = spKept
		}
		return pn, targText, targType, nil, kept, true
	}

	sel, ok := unwrapParen(rcall.Fun).(*syntax.SelectorExpr)
	if !ok || sel.Sel == nil {
		return nil, "", nil, nil, nil, false
	}

	// Case 2: Package-qualified reflect calls (TypeOf, PointerTo, PtrTo, SliceOf).
	if qn, ok := sel.X.(*syntax.Name); ok {
		pn, ok := s.info.Uses[qn].(*types2.PkgName)
		if ok && pkgs[pn] != nil {
			if len(rcall.ArgList) != 1 {
				return nil, "", nil, nil, nil, false
			}
			switch sel.Sel.Value {
			case "TypeOf":
				return s.extractPureExprReflectType(f, pn, rcall, rcall.ArgList[0], rctx)
			case "PointerTo", "PtrTo":
				innerCall, ok := unwrapParen(rcall.ArgList[0]).(*syntax.CallExpr)
				if !ok {
					return nil, "", nil, nil, nil, false
				}
				innerPkg, _, innerType, args, _, ok := s.extractStaticReflectTarget(f, innerCall, pkgs, allFilePkgs, rctx)
				if !ok || innerPkg != pn {
					return nil, "", nil, nil, nil, false
				}
				derived := types2.NewPointer(innerType)
				spelled, kept, ok := s.spellNextTypeWithRefs(f, rcall.Pos(), derived)
				if !ok {
					return nil, "", nil, nil, nil, false
				}
				return pn, spelled, derived, args, kept, true
			case "SliceOf":
				innerCall, ok := unwrapParen(rcall.ArgList[0]).(*syntax.CallExpr)
				if !ok {
					return nil, "", nil, nil, nil, false
				}
				innerPkg, _, innerType, args, _, ok := s.extractStaticReflectTarget(f, innerCall, pkgs, allFilePkgs, rctx)
				if !ok || innerPkg != pn {
					return nil, "", nil, nil, nil, false
				}
				derived := types2.NewSlice(innerType)
				spelled, kept, ok := s.spellNextTypeWithRefs(f, rcall.Pos(), derived)
				if !ok {
					return nil, "", nil, nil, nil, false
				}
				return pn, spelled, derived, args, kept, true
			}
			return nil, "", nil, nil, nil, false
		}
	}

	// Case 3: Chained method calls on static reflect.Type or reflect.ValueOf(pure).Type().
	if len(rcall.ArgList) != 0 {
		return nil, "", nil, nil, nil, false
	}
	recvCall, ok := unwrapParen(sel.X).(*syntax.CallExpr)
	if !ok || recvCall.HasDots {
		return nil, "", nil, nil, nil, false
	}
	switch sel.Sel.Value {
	case "Type":
		vsel, ok := unwrapParen(recvCall.Fun).(*syntax.SelectorExpr)
		if !ok || vsel.Sel == nil || vsel.Sel.Value != "ValueOf" || len(recvCall.ArgList) != 1 {
			return nil, "", nil, nil, nil, false
		}
		qn, ok := vsel.X.(*syntax.Name)
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		pn, ok := s.info.Uses[qn].(*types2.PkgName)
		if !ok || pkgs[pn] == nil {
			return nil, "", nil, nil, nil, false
		}
		return s.extractPureExprReflectType(f, pn, recvCall, recvCall.ArgList[0], rctx)
	case "Elem":
		pn, _, innerType, args, _, ok := s.extractStaticReflectTarget(f, recvCall, pkgs, allFilePkgs, rctx)
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		var elemType types2.Type
		switch u := innerType.Underlying().(type) {
		case *types2.Pointer:
			elemType = u.Elem()
		case *types2.Slice:
			elemType = u.Elem()
		case *types2.Array:
			elemType = u.Elem()
		case *types2.Map:
			elemType = u.Elem()
		case *types2.Chan:
			elemType = u.Elem()
		default:
			return nil, "", nil, nil, nil, false
		}
		spelled, kept, ok := s.spellNextTypeWithRefs(f, rcall.Pos(), elemType)
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		return pn, spelled, elemType, args, kept, true
	case "Key":
		pn, _, innerType, args, _, ok := s.extractStaticReflectTarget(f, recvCall, pkgs, allFilePkgs, rctx)
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		mp, ok := innerType.Underlying().(*types2.Map)
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		spelled, kept, ok := s.spellNextTypeWithRefs(f, rcall.Pos(), mp.Key())
		if !ok {
			return nil, "", nil, nil, nil, false
		}
		return pn, spelled, mp.Key(), args, kept, true
	}
	return nil, "", nil, nil, nil, false
}

func (s *nextScan) extractPureExprReflectType(f *syntax.File, pn *types2.PkgName, callSite *syntax.CallExpr, rawArg syntax.Expr, rctx *nextReflectContext) (*types2.PkgName, string, types2.Type, []syntax.Expr, map[*types2.PkgName]int, bool) {
	arg := unwrapParen(rawArg)
	if !nextIsPureExpr(s.info, arg) {
		return nil, "", nil, nil, nil, false
	}
	// Package-level initializers derive initialization order from package-variable
	// references; dropping such a reference would reorder package initialization.
	if !rctx.inFuncCalls[callSite] && nextExprRefsPkgVar(s.info, arg) {
		return nil, "", nil, nil, nil, false
	}
	argType := s.info.TypeOf(arg)
	if argType == nil || types2.IsInterface(argType) {
		return nil, "", nil, nil, nil, false
	}
	if b, ok := argType.(*types2.Basic); ok && b.Info()&types2.IsUntyped != 0 {
		argType = types2.Default(argType)
	}
	spelled, kept, ok := s.spellNextTypeWithRefs(f, arg.Pos(), argType)
	if !ok {
		return nil, "", nil, nil, nil, false
	}
	return pn, spelled, argType, []syntax.Expr{arg}, kept, true
}

func nextExprRefsPkgVar(info *types2.Info, e syntax.Expr) bool {
	if info == nil || e == nil {
		return false
	}
	found := false
	syntax.Inspect(e, func(n syntax.Node) bool {
		if id, ok := n.(*syntax.Name); ok {
			if v, ok := info.Uses[id].(*types2.Var); ok && v != nil && !v.IsField() {
				if pkg := v.Pkg(); pkg != nil && v.Parent() == pkg.Scope() {
					found = true
					return false
				}
			}
		}
		return !found
	})
	return found
}

func nextIsPureExpr(info *types2.Info, e syntax.Expr) bool {
	if info == nil || e == nil {
		return false
	}
	if _, ok := nextTypeAndValueConst(info, e); ok {
		return true
	}
	switch e := unwrapParen(e).(type) {
	case *syntax.Name:
		if e.Value == "nil" {
			return false
		}
		switch info.Uses[e].(type) {
		case *types2.Var, *types2.Const:
			return true
		}
		return false
	case *syntax.BasicLit:
		return true
	case *syntax.Operation:
		if (e.Op == syntax.And || e.Op == syntax.Add || e.Op == syntax.Sub) && e.Y == nil {
			return nextIsPureExpr(info, e.X)
		}
	case *syntax.CompositeLit:
		litType := info.TypeOf(e)
		if litType == nil {
			return false
		}
		under := litType.Underlying()
		if mp, isMap := under.(*types2.Map); isMap && len(e.ElemList) > 0 && nextTypeCanHoldInterface(mp.Key(), make(map[types2.Type]bool)) {
			return false
		}
		_, isStruct := under.(*types2.Struct)
		for _, el := range e.ElemList {
			if kv, ok := el.(*syntax.KeyValueExpr); ok {
				if !isStruct && !nextIsPureExpr(info, kv.Key) {
					return false
				}
				if !nextIsPureExpr(info, kv.Value) {
					return false
				}
				continue
			}
			if !nextIsPureExpr(info, el) {
				return false
			}
		}
		return true
	}
	return false
}

func nextTypeCanHoldInterface(t types2.Type, seen map[types2.Type]bool) bool {
	if t == nil {
		return false
	}
	t = types2.Unalias(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	if _, isTP := t.(*types2.TypeParam); isTP {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types2.Interface:
		return true
	case *types2.Array:
		return u.Len() > 0 && nextTypeCanHoldInterface(u.Elem(), seen)
	case *types2.Struct:
		for i := range u.NumFields() {
			if nextTypeCanHoldInterface(u.Field(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

func (s *nextScan) pkgNameAccessibleAt(f *syntax.File, pos syntax.Pos, pn *types2.PkgName) bool {
	if pn == nil || pn.Name() == "." || pn.Name() == "_" {
		return false
	}
	scope := s.innermostScope(f, pos)
	if scope == nil {
		return true
	}
	return scope.LookupParent(pn.Name(), pos) == pn
}

func (s *nextScan) spellImportedPkgQual(f *syntax.File, pos syntax.Pos, targetPath string) (*types2.PkgName, string, bool) {
	for _, decl := range f.DeclList {
		imp, ok := decl.(*syntax.ImportDecl)
		if !ok {
			continue
		}
		pn := s.info.PkgNameOf(imp)
		if pn != nil && pn.Imported() != nil && pn.Imported().Path() == targetPath && s.pkgNameAccessibleAt(f, pos, pn) {
			return pn, pn.Name(), true
		}
	}
	return nil, "", false
}

func (s *nextScan) spellNextTypeWithRefs(f *syntax.File, pos syntax.Pos, t types2.Type) (string, map[*types2.PkgName]int, bool) {
	used := make(map[*types2.PkgName]int)
	spelled, ok := s.spellNextType(f, pos, t, used)
	if !ok {
		return "", nil, false
	}
	return spelled, used, true
}

func (s *nextScan) spellNextSig(f *syntax.File, pos syntax.Pos, sig *types2.Signature, used map[*types2.PkgName]int) (string, bool) {
	if sig == nil || sig.TypeParams().Len() > 0 {
		return "", false
	}
	var b strings.Builder
	b.WriteByte('(')
	for i := range sig.Params().Len() {
		if i > 0 {
			b.WriteString(", ")
		}
		pt := sig.Params().At(i).Type()
		if sig.Variadic() && i == sig.Params().Len()-1 {
			sl, ok := types2.Unalias(pt).(*types2.Slice)
			if !ok {
				return "", false
			}
			elem, ok := s.spellNextType(f, pos, sl.Elem(), used)
			if !ok {
				return "", false
			}
			b.WriteString("...")
			b.WriteString(elem)
			continue
		}
		sp, ok := s.spellNextType(f, pos, pt, used)
		if !ok {
			return "", false
		}
		b.WriteString(sp)
	}
	b.WriteByte(')')
	switch sig.Results().Len() {
	case 0:
	case 1:
		sp, ok := s.spellNextType(f, pos, sig.Results().At(0).Type(), used)
		if !ok {
			return "", false
		}
		b.WriteByte(' ')
		b.WriteString(sp)
	default:
		b.WriteString(" (")
		for i := range sig.Results().Len() {
			if i > 0 {
				b.WriteString(", ")
			}
			sp, ok := s.spellNextType(f, pos, sig.Results().At(i).Type(), used)
			if !ok {
				return "", false
			}
			b.WriteString(sp)
		}
		b.WriteByte(')')
	}
	return b.String(), true
}

func (s *nextScan) spellNamedObj(f *syntax.File, pos syntax.Pos, obj *types2.TypeName, targsList *types2.TypeList, used map[*types2.PkgName]int) (string, bool) {
	if obj == nil {
		return "", false
	}
	baseName := ""
	var matchedPn *types2.PkgName
	if obj.Pkg() == nil {
		if s.nameShadowedAt(f, pos, obj.Name()) {
			return "", false
		}
		baseName = obj.Name()
	} else {
		fileScope := s.info.Scopes[f]
		samePkg := fileScope != nil && fileScope.Parent() == obj.Pkg().Scope()
		if !samePkg && !obj.Exported() {
			return "", false
		}
		if samePkg {
			if scope := s.innermostScope(f, pos); scope != nil {
				if found := scope.LookupParent(obj.Name(), pos); found == obj {
					baseName = obj.Name()
				}
			}
		} else {
			for _, decl := range f.DeclList {
				imp, ok := decl.(*syntax.ImportDecl)
				if !ok {
					continue
				}
				pn := s.info.PkgNameOf(imp)
				if pn != nil && pn.Imported() == obj.Pkg() && s.pkgNameAccessibleAt(f, pos, pn) {
					baseName = pn.Name() + "." + obj.Name()
					matchedPn = pn
					break
				}
			}
			if baseName == "" {
				if scope := s.innermostScope(f, pos); scope != nil {
					if found := scope.LookupParent(obj.Name(), pos); found == obj {
						baseName = obj.Name()
					}
				}
			}
		}
	}
	if baseName == "" {
		return "", false
	}
	if targsList.Len() == 0 {
		if matchedPn != nil && used != nil {
			used[matchedPn]++
		}
		return baseName, true
	}
	var subUsed map[*types2.PkgName]int
	if used != nil {
		subUsed = make(map[*types2.PkgName]int)
	}
	targs := make([]string, targsList.Len())
	for i := range targsList.Len() {
		sp, ok := s.spellNextType(f, pos, targsList.At(i), subUsed)
		if !ok {
			return "", false
		}
		targs[i] = sp
	}
	if used != nil {
		if matchedPn != nil {
			used[matchedPn]++
		}
		for k, v := range subUsed {
			used[k] += v
		}
	}
	return baseName + "[" + strings.Join(targs, ", ") + "]", true
}

func (s *nextScan) spellNextType(f *syntax.File, pos syntax.Pos, t types2.Type, used map[*types2.PkgName]int) (string, bool) {
	if al, ok := t.(*types2.Alias); ok && al != nil && al.Obj() != nil && al.Obj().Pkg() != nil {
		var subUsed map[*types2.PkgName]int
		if used != nil {
			subUsed = make(map[*types2.PkgName]int)
		}
		if sp, okU := s.spellNextUnaliased(f, pos, types2.Unalias(t), subUsed); okU {
			for k, v := range subUsed {
				used[k] += v
			}
			return sp, true
		}
		if al.TypeParams().Len() > 0 && al.TypeArgs().Len() == 0 {
			return "", false
		}
		return s.spellNamedObj(f, pos, al.Obj(), al.TypeArgs(), used)
	}
	return s.spellNextUnaliased(f, pos, types2.Unalias(t), used)
}

func (s *nextScan) spellNextUnaliased(f *syntax.File, pos syntax.Pos, u types2.Type, used map[*types2.PkgName]int) (string, bool) {
	switch u := u.(type) {
	case *types2.Basic:
		if u.Info()&types2.IsUntyped != 0 || u.Kind() == types2.Invalid {
			return "", false
		}
		if u.Kind() == types2.UnsafePointer {
			pn, qual, ok := s.spellImportedPkgQual(f, pos, "unsafe")
			if !ok {
				return "", false
			}
			if used != nil {
				used[pn]++
			}
			return qual + ".Pointer", true
		}
		name := types2.Typ[u.Kind()].Name()
		if s.nameShadowedAt(f, pos, name) {
			return "", false
		}
		return name, true
	case *types2.Pointer:
		elem, ok := s.spellNextType(f, pos, u.Elem(), used)
		if !ok {
			return "", false
		}
		return "*" + elem, true
	case *types2.Slice:
		elem, ok := s.spellNextType(f, pos, u.Elem(), used)
		if !ok {
			return "", false
		}
		return "[]" + elem, true
	case *types2.Array:
		if u.Len() < 0 {
			return "", false
		}
		elem, ok := s.spellNextType(f, pos, u.Elem(), used)
		if !ok {
			return "", false
		}
		return fmt.Sprintf("[%d]%s", u.Len(), elem), true
	case *types2.Map:
		k, okK := s.spellNextType(f, pos, u.Key(), used)
		v, okV := s.spellNextType(f, pos, u.Elem(), used)
		if !okK || !okV {
			return "", false
		}
		return "map[" + k + "]" + v, true
	case *types2.Chan:
		elem, ok := s.spellNextType(f, pos, u.Elem(), used)
		if !ok {
			return "", false
		}
		switch u.Dir() {
		case types2.RecvOnly:
			return "<-chan " + elem, true
		case types2.SendOnly:
			return "chan<- " + elem, true
		default:
			if strings.HasPrefix(elem, "<-chan ") {
				return "chan (" + elem + ")", true
			}
			return "chan " + elem, true
		}
	case *types2.Signature:
		sigText, ok := s.spellNextSig(f, pos, u, used)
		if !ok {
			return "", false
		}
		return "func" + sigText, true
	case *types2.Interface:
		if !u.IsMethodSet() {
			return "", false
		}
		if u.NumMethods() == 0 {
			if !s.nameShadowedAt(f, pos, "any") {
				return "any", true
			}
			return "interface{}", true
		}
		var methods []string
		for i := range u.NumMethods() {
			m := u.Method(i)
			if !m.Exported() {
				fileScope := s.info.Scopes[f]
				if fileScope == nil || m.Pkg() == nil || fileScope.Parent() != m.Pkg().Scope() {
					return "", false
				}
			}
			msig, ok := m.Type().(*types2.Signature)
			if !ok {
				return "", false
			}
			st, ok := s.spellNextSig(f, pos, msig, used)
			if !ok {
				return "", false
			}
			methods = append(methods, m.Name()+st)
		}
		return "interface{ " + strings.Join(methods, "; ") + " }", true
	case *types2.TypeParam:
		name := u.Obj().Name()
		if scope := s.innermostScope(f, pos); scope != nil {
			if found := scope.LookupParent(name, pos); found == u.Obj() {
				return name, true
			}
		}
		return "", false
	case *types2.Named:
		if u.TypeParams().Len() > 0 && u.TypeArgs().Len() == 0 {
			return "", false
		}
		return s.spellNamedObj(f, pos, u.Obj(), u.TypeArgs(), used)
	}
	return "", false
}

func (s *nextScan) innermostScope(f *syntax.File, pos syntax.Pos) *types2.Scope {
	fileScope := s.info.Scopes[f]
	if fileScope == nil {
		return nil
	}
	return fileScope.Innermost(pos)
}

func (s *nextScan) nameShadowedAt(f *syntax.File, pos syntax.Pos, name string) bool {
	scope := s.innermostScope(f, pos)
	if scope == nil {
		return false
	}
	obj := scope.LookupParent(name, pos)
	if obj == nil {
		return false
	}
	if obj.Parent() == types2.Universe {
		return false
	}
	if pn, ok := obj.(*types2.PkgName); ok && pn.Imported() != nil && pn.Imported().Path() == "comptime" {
		return false
	}
	return true
}

func (s *nextScan) nextTypeForArgText(idx *syntax.IndexExpr) (string, bool) {
	endPos, ok := syntax.BracketEnd(s.src, idx.Pos(), syntax.LogosMode)
	if !ok {
		return "", false
	}
	st, err1 := offsetOf(s.starts, len(s.src), idx.Pos())
	en, err2 := offsetOf(s.starts, len(s.src), endPos)
	if err1 != nil || err2 != nil || st+1 >= en-1 {
		return "", false
	}
	if _, blocked := scanComments(s.src, st+1, en-1, en-1); blocked {
		return "", false
	}
	text := strings.TrimSpace(string(s.src[st+1 : en-1]))
	text = strings.TrimSpace(strings.TrimSuffix(text, ","))
	return text, text != ""
}

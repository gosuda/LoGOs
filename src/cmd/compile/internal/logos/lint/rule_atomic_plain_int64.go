// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"cmp"
	"fmt"
	"slices"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// atomicPlainInt64 is portability::atomic_plain_int64 (SPEC Sec 1.2): a
// sync/atomic call whose 64-bit operation takes the address of a plain int64
// or uint64 value. A 32-bit target cannot promise 8-byte alignment for such
// a value, so the call can fault; the autofix replaces the declared type
// with atomic.Int64, atomic.Uint64, which aligns itself. Language neutral,
// and a warning.
var atomicPlainInt64 = Rule{
	ID:    "portability::atomic_plain_int64",
	Group: Portability,
	Go:    true,
	Check: checkAtomicPlainInt64,
}

type atomic64Op struct {
	wrapper string
	method  string
	arity   int
}

// atomic64Funcs maps each sync/atomic 64-bit function to the wrapper type,
// method name, and argument count that replaces a plain value.
var atomic64Funcs = map[string]atomic64Op{
	"LoadInt64":            {"atomic.Int64", "Load", 1},
	"StoreInt64":           {"atomic.Int64", "Store", 2},
	"AddInt64":             {"atomic.Int64", "Add", 2},
	"SwapInt64":            {"atomic.Int64", "Swap", 2},
	"CompareAndSwapInt64":  {"atomic.Int64", "CompareAndSwap", 3},
	"AndInt64":             {"atomic.Int64", "And", 2},
	"OrInt64":              {"atomic.Int64", "Or", 2},
	"LoadUint64":           {"atomic.Uint64", "Load", 1},
	"StoreUint64":          {"atomic.Uint64", "Store", 2},
	"AddUint64":            {"atomic.Uint64", "Add", 2},
	"SwapUint64":           {"atomic.Uint64", "Swap", 2},
	"CompareAndSwapUint64": {"atomic.Uint64", "CompareAndSwap", 3},
	"AndUint64":            {"atomic.Uint64", "And", 2},
	"OrUint64":             {"atomic.Uint64", "Or", 2},
}

type atomicDecl struct {
	file       *syntax.File
	typeExpr   syntax.Expr
	canRewrite bool
	isField    bool
}

func checkAtomicPlainInt64(pass *Pass) {
	decls := declarationInfos(pass)
	atomicObjs := logosAtomicObjects(pass)
	reported := make(map[types2.Object]bool)
	var rewriter *atomicRewriter
	for _, f := range pass.Files {
		syntax.Inspect(f, func(n syntax.Node) bool {
			call, ok := n.(*syntax.CallExpr)
			if !ok || len(call.ArgList) == 0 {
				return true
			}
			op, fnName, ok := atomic64Call(pass, call)
			if !ok {
				return true
			}
			obj := plainInt64Address(pass, call.ArgList[0])
			if obj == nil || reported[obj] {
				return true
			}
			if atomicObjs[obj] {
				return true
			}
			decl, ok := decls[obj]
			if !ok {
				return true
			}
			reported[obj] = true
			if rewriter == nil {
				rewriter = newAtomicRewriter(pass)
			}
			fix := Fix{
				Description: "declare " + obj.Name() + " as " + op.wrapper,
				Replacement: op.wrapper,
			}.WithEdits(rewriter.companionEdits(obj, decl, op.wrapper))
			pass.Report(Diagnostic{
				Pos: decl.typeExpr.Pos(),
				End: syntax.EndPos(decl.typeExpr),
				Message: fmt.Sprintf("sync/atomic %s on the address of the plain %s %s: declare it %s",
					fnName, obj.Type().String(), obj.Name(), op.wrapper),
				Fixes: []Fix{fix},
			})
			return true
		})
	}
}

func logosAtomicObjects(pass *Pass) map[types2.Object]bool {
	out := make(map[types2.Object]bool)
	dirs := scanDirectives(pass.in)
	for _, a := range dirs.Atomics {
		out[a.Object] = true
	}
	return out
}

// declarationInfos maps each variable and field object to its declaration
// type expression and whether changing that type expression in place is
// isolated to that single uninitialized binding.
func declarationInfos(pass *Pass) map[types2.Object]atomicDecl {
	out := make(map[types2.Object]atomicDecl)
	for _, f := range pass.Files {
		sharedFieldTypes := make(map[syntax.Expr]int)
		syntax.Inspect(f, func(n syntax.Node) bool {
			if st, ok := n.(*syntax.StructType); ok {
				for _, fld := range st.FieldList {
					if fld.Type != nil {
						sharedFieldTypes[fld.Type]++
					}
				}
			}
			return true
		})
		syntax.Inspect(f, func(n syntax.Node) bool {
			switch d := n.(type) {
			case *syntax.VarDecl:
				for _, name := range d.NameList {
					obj := pass.in.defObject(name)
					if obj == nil {
						continue
					}
					if d.Type != nil {
						out[obj] = atomicDecl{
							file:       f,
							typeExpr:   d.Type,
							canRewrite: len(d.NameList) == 1 && d.Values == nil,
						}
					} else if d.Values != nil {
						out[obj] = atomicDecl{
							file:     f,
							typeExpr: d.Values,
						}
					}
				}
			case *syntax.Field:
				if d.Name != nil && d.Type != nil {
					if obj := pass.in.defObject(d.Name); obj != nil {
						_, hasDefault := d.Type.(*syntax.FieldDefault)
						out[obj] = atomicDecl{
							file:       f,
							typeExpr:   d.Type,
							canRewrite: !hasDefault && sharedFieldTypes[d.Type] == 1,
							isField:    true,
						}
					}
				}
			}
			return true
		})
	}
	return out
}

type atomicRewriter struct {
	pass             *Pass
	useCounts        map[types2.Object]int
	blockedFields    map[types2.Object]bool
	allFieldsBlocked bool
}

func newAtomicRewriter(pass *Pass) *atomicRewriter {
	r := &atomicRewriter{
		pass:          pass,
		useCounts:     make(map[types2.Object]int),
		blockedFields: make(map[types2.Object]bool),
	}
	if pass.Info == nil {
		return r
	}
	for _, obj := range pass.Info.Uses {
		if obj != nil {
			r.useCounts[obj]++
		}
	}
	if pass.in.index().syntaxImports["comptime"] || len(scanDirectives(pass.in).Layouts) > 0 {
		r.allFieldsBlocked = true
		return r
	}
	for _, f := range pass.Files {
		syntax.Inspect(f, func(n syntax.Node) bool {
			if _, ok := n.(*syntax.ConstForStmt); ok {
				r.allFieldsBlocked = true
				return false
			}
			lit, ok := n.(*syntax.CompositeLit)
			if !ok || len(lit.ElemList) == 0 {
				return true
			}
			unkeyed := false
			for _, elem := range lit.ElemList {
				if _, kv := elem.(*syntax.KeyValueExpr); !kv {
					unkeyed = true
					if sp, ok := elem.(*syntax.SpreadExpr); ok {
						r.blockStructFields(TypeOf(sp.X))
					}
				}
			}
			if unkeyed {
				r.blockStructFields(TypeOf(lit))
			}
			return true
		})
	}
	return r
}

func (r *atomicRewriter) blockStructFields(t types2.Type) {
	if t == nil {
		return
	}
	if ptr, ok := t.Underlying().(*types2.Pointer); ok {
		t = ptr.Elem()
	}
	st, ok := t.Underlying().(*types2.Struct)
	if !ok {
		return
	}
	for i := range st.NumFields() {
		r.blockedFields[st.Field(i)] = true
	}
}

type rawByteEdit struct {
	start, end int
	pos, stop  syntax.Pos
	text       string
}

func (r *atomicRewriter) companionEdits(obj types2.Object, decl atomicDecl, wrapper string) []SpanEdit {
	if r.pass.Info == nil || r.pass.Pkg == nil || !decl.canRewrite || obj.Exported() {
		return nil
	}
	basic, ok := obj.Type().(*types2.Basic)
	if !ok || (basic.Kind() != types2.Int64 && basic.Kind() != types2.Uint64) {
		return nil
	}
	if decl.isField && (r.allFieldsBlocked || r.blockedFields[obj]) {
		return nil
	}
	src := r.pass.Source(decl.file)
	if len(src) == 0 {
		return nil
	}
	if !r.atomicImportedAt(decl.file, decl.typeExpr.Pos()) {
		return nil
	}
	declStart, ok1 := sourceOffset(src, decl.typeExpr.Pos())
	declEnd, ok2 := sourceOffset(src, syntax.EndPos(decl.typeExpr))
	if !ok1 || !ok2 || declStart >= declEnd {
		return nil
	}
	mode := syntax.Mode(0)
	if r.pass.Kind == KindLgo {
		mode = syntax.LogosMode
	}

	var matchedCalls int
	var edits []rawByteEdit
	failed := false
	var walk func(syntax.Node)
	walk = func(n syntax.Node) {
		if n == nil || failed {
			return
		}
		syntax.Inspect(n, func(cur syntax.Node) bool {
			if cur == nil || failed {
				return false
			}
			if cur == n {
				return true
			}
			call, ok := cur.(*syntax.CallExpr)
			if !ok {
				return true
			}
			walk(call)
			if failed {
				return false
			}
			r.tryRecordCall(src, mode, obj, wrapper, call, &matchedCalls, &edits, &failed)
			return false
		})
	}
	walk(decl.file)
	if failed || matchedCalls == 0 || matchedCalls != r.useCounts[obj] || len(edits) == 0 {
		return nil
	}

	all := make([]rawByteEdit, 0, 1+len(edits))
	all = append(all, rawByteEdit{start: declStart, end: declEnd})
	all = append(all, edits...)
	slices.SortFunc(all, func(a, b rawByteEdit) int {
		return cmp.Compare(a.start, b.start)
	})
	for i := 1; i < len(all); i++ {
		if all[i-1].end > all[i].start {
			return nil
		}
	}

	slices.SortFunc(edits, func(a, b rawByteEdit) int {
		return cmp.Compare(a.start, b.start)
	})
	out := make([]SpanEdit, len(edits))
	for i, e := range edits {
		out[i] = SpanEdit{
			Pos:         e.pos,
			End:         e.stop,
			Replacement: e.text,
		}
	}
	return out
}

func (r *atomicRewriter) atomicImportedAt(file *syntax.File, pos syntax.Pos) bool {
	scope := r.pass.Pkg.Scope().Innermost(pos)
	if scope == nil && r.pass.Info != nil {
		scope = r.pass.Info.Scopes[file]
	}
	if scope == nil {
		return false
	}
	pkg, ok := scope.LookupParent("atomic", pos).(*types2.PkgName)
	return ok && pkg.Imported() != nil && pkg.Imported().Path() == "sync/atomic"
}

func (r *atomicRewriter) tryRecordCall(
	src []byte,
	mode syntax.Mode,
	obj types2.Object,
	wrapper string,
	call *syntax.CallExpr,
	matchedCalls *int,
	edits *[]rawByteEdit,
	failed *bool,
) {
	if len(call.ArgList) == 0 {
		return
	}
	op, _, ok := atomic64Call(r.pass, call)
	if !ok {
		return
	}
	targetObj, targetExpr := plainInt64Target(r.pass, call.ArgList[0])
	if targetObj != obj {
		return
	}
	if op.wrapper != wrapper || call.HasDots || len(call.ArgList) != op.arity {
		*failed = true
		return
	}
	callPos := syntax.StartPos(call)
	callStop, ok := syntax.ParenEnd(src, call.Pos(), mode)
	if !ok {
		*failed = true
		return
	}
	callStart, ok1 := sourceOffset(src, callPos)
	callEnd, ok2 := sourceOffset(src, callStop)
	if !ok1 || !ok2 || callStart >= callEnd || src[callEnd-1] != ')' {
		*failed = true
		return
	}
	recvStart, ok3 := sourceOffset(src, syntax.StartPos(targetExpr))
	recvEnd, ok4 := sourceOffset(src, targetEndPos(targetExpr))
	if !ok3 || !ok4 || recvStart >= recvEnd {
		*failed = true
		return
	}
	for _, inner := range *edits {
		if inner.start < recvEnd && inner.end > recvStart {
			*failed = true
			return
		}
	}
	recvText := string(src[recvStart:recvEnd])

	var argsText string
	var remaining []rawByteEdit
	if len(call.ArgList) > 1 {
		argStart, ok := sourceOffset(src, syntax.StartPos(call.ArgList[1]))
		argEnd := callEnd - 1
		if !ok || argStart > argEnd {
			*failed = true
			return
		}
		var inner []rawByteEdit
		for _, e := range *edits {
			if e.start >= callStart && e.end <= callEnd {
				if e.start < argStart || e.end > argEnd {
					*failed = true
					return
				}
				inner = append(inner, e)
			} else {
				remaining = append(remaining, e)
			}
		}
		spliced, ok := spliceInnerEdits(src, argStart, argEnd, inner)
		if !ok {
			*failed = true
			return
		}
		argsText = spliced
	} else {
		for _, e := range *edits {
			if e.start >= callStart && e.end <= callEnd {
				*failed = true
				return
			}
			remaining = append(remaining, e)
		}
	}

	*matchedCalls++
	*edits = append(remaining, rawByteEdit{
		start: callStart,
		end:   callEnd,
		pos:   callPos,
		stop:  callStop,
		text:  recvText + "." + op.method + "(" + argsText + ")",
	})
}

func targetEndPos(expr syntax.Expr) syntax.Pos {
	if sel, ok := expr.(*syntax.SelectorExpr); ok {
		return syntax.EndPos(sel.Sel)
	}
	return syntax.EndPos(expr)
}

func spliceInnerEdits(src []byte, from, to int, inner []rawByteEdit) (string, bool) {
	if len(inner) == 0 {
		return string(src[from:to]), true
	}
	slices.SortFunc(inner, func(a, b rawByteEdit) int {
		return cmp.Compare(a.start, b.start)
	})
	var out []byte
	cursor := from
	for _, e := range inner {
		if e.start < cursor || e.end > to {
			return "", false
		}
		out = append(out, src[cursor:e.start]...)
		out = append(out, e.text...)
		cursor = e.end
	}
	out = append(out, src[cursor:to]...)
	return string(out), true
}

// atomic64Call reports whether call is a 64-bit sync/atomic function and
// returns its operation descriptor and function spelling.
func atomic64Call(pass *Pass, call *syntax.CallExpr) (atomic64Op, string, bool) {
	if !atomicQualifiedCall(pass, call) {
		return atomic64Op{}, "", false
	}
	sel := syntax.Unparen(call.Fun).(*syntax.SelectorExpr)
	op, ok := atomic64Funcs[sel.Sel.Value]
	if !ok {
		return atomic64Op{}, "", false
	}
	return op, "atomic." + sel.Sel.Value, true
}

// plainInt64Address returns the variable whose address arg takes.
func plainInt64Address(pass *Pass, arg syntax.Expr) types2.Object {
	obj, _ := plainInt64Target(pass, arg)
	return obj
}

func plainInt64Target(pass *Pass, arg syntax.Expr) (types2.Object, syntax.Expr) {
	op, ok := syntax.Unparen(arg).(*syntax.Operation)
	if !ok || op.Op != syntax.And || op.Y != nil {
		return nil, nil
	}
	target := syntax.Unparen(op.X)
	var obj types2.Object
	switch x := target.(type) {
	case *syntax.Name:
		obj = pass.in.useObject(x)
	case *syntax.SelectorExpr:
		if pass.in.Info != nil {
			if sel := pass.in.Info.Selections[x]; sel != nil && sel.Kind() == types2.FieldVal {
				obj = sel.Obj()
			}
		}
	default:
		return nil, nil
	}
	if obj == nil || !isPlainInt64(obj.Type()) {
		return nil, nil
	}
	return obj, target
}

func isPlainInt64(t types2.Type) bool {
	return hasBasicKind(t, types2.Int64) || hasBasicKind(t, types2.Uint64)
}

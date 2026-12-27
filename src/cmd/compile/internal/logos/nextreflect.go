// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/editmap"
)

const nextRuleReflect = "reflect-comptime"

// ScanNextReflect scans Go/LoGOs files for statically resolvable reflection
// queries that can be migrated to virtual package comptime.
func ScanNextReflect(info *types2.Info, files []*syntax.File, src map[*syntax.File][]byte, names map[*syntax.File]string) []NextFileReport {
	s := &nextScan{info: info}
	var out []NextFileReport
	for _, f := range files {
		data := src[f]
		if data == nil {
			continue
		}
		sum := sha256.Sum256(data)
		name := names[f]
		if name == "" {
			name = f.Pos().Base().Filename()
		}
		s.src = data
		s.starts = editmap.LineStarts(data)
		s.edits = nil
		s.tasks = nil
		s.reflectFile(f)
		out = append(out, NextFileReport{
			File:  name,
			Sum:   hex.EncodeToString(sum[:]),
			Edits: s.edits,
			Tasks: s.tasks,
		})
	}
	return out
}

type nextReflectEvent struct {
	call     *syntax.CallExpr
	pkg      *types2.PkgName
	start    int
	end      int
	trailing string
	rep      string
	eligible bool
}

func (s *nextScan) reflectFile(f *syntax.File) {
	if s.info == nil {
		return
	}
	var reflectImps []*syntax.ImportDecl
	reflectPkgs := make(map[*types2.PkgName]*syntax.ImportDecl)
	comptimeQual := ""
	for _, decl := range f.DeclList {
		imp, ok := decl.(*syntax.ImportDecl)
		if !ok || imp.Path == nil {
			continue
		}
		pn := s.info.PkgNameOf(imp)
		if pn == nil || pn.Imported() == nil {
			continue
		}
		switch pn.Imported().Path() {
		case "reflect":
			if pn.Name() != "." && pn.Name() != "_" {
				reflectPkgs[pn] = imp
				reflectImps = append(reflectImps, imp)
			}
		case "comptime":
			if pn.Name() != "." && pn.Name() != "_" {
				comptimeQual = pn.Name()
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

	var events []nextReflectEvent
	rewrittenPkgRefs := make(map[*types2.PkgName]int)
	var visit func(syntax.Node) bool
	visit = func(n syntax.Node) bool {
		call, ok := n.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if ev, ok := s.matchReflectQueryCall(f, call, reflectPkgs, qual); ok {
			events = append(events, ev)
			if ev.eligible {
				rewrittenPkgRefs[ev.pkg]++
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

	totalPkgRefs := make(map[*types2.PkgName]int)
	syntax.Inspect(f, func(n syntax.Node) bool {
		id, ok := n.(*syntax.Name)
		if !ok {
			return true
		}
		if pn, ok := s.info.Uses[id].(*types2.PkgName); ok && reflectPkgs[pn] != nil {
			totalPkgRefs[pn]++
		}
		return true
	})

	anyEligible := false
	for _, ev := range events {
		if !ev.eligible {
			s.tasks = append(s.tasks, NextTask{
				Category:    "ai-patch",
				Rule:        nextRuleReflect,
				StartLine:   int(ev.call.Pos().Line()),
				EndLine:     int(syntax.EndPos(ev.call).Line()),
				Instruction: "replace dynamic reflect inspection with comptime intrinsics (const for over comptime.Fields[T](), const if predicates, or const switch) where types are known at compile time",
			})
			continue
		}
		anyEligible = true
		rep := ev.rep
		s.emitEdit(nextRuleReflect, ev.start, ev.end, rep+ev.trailing)
	}
	if !anyEligible || comptimeQual != "" {
		return
	}
	// Update or add the "comptime" import declaration when at least one
	// reflection query was rewritten.
	imp := reflectImps[0]
	pn := s.info.PkgNameOf(imp)
	specPos := imp.Path.Pos()
	if imp.LocalPkgName != nil {
		specPos = imp.LocalPkgName.Pos()
	}
	start, errS := offsetOf(s.starts, len(s.src), specPos)
	end, okE := s.endOf(imp.Path)
	if errS != nil || !okE || start >= end {
		return
	}
	if pn != nil && totalPkgRefs[pn] > 0 && totalPkgRefs[pn] == rewrittenPkgRefs[pn] {
		s.emitEdit(nextRuleReflect, start, end, `"comptime"`)
		return
	}
	origSpec := strings.TrimSpace(string(s.src[start:end]))
	if imp.Group != nil {
		s.emitEdit(nextRuleReflect, start, end, "\"comptime\"\n\t"+origSpec)
	} else if kwStart := s.importKeywordStart(start); kwStart >= 0 {
		s.emitEdit(nextRuleReflect, kwStart, end, "import (\n\t\"comptime\"\n\t"+origSpec+"\n)")
	}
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
	case "TypeOf", "TypeFor", "ValueOf", "DeepEqual", "New", "Zero":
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

func nextInComptimeLayoutPos(f *syntax.File, target *syntax.CallExpr) bool {
	inPos := false
	for _, decl := range f.DeclList {
		switch d := decl.(type) {
		case *syntax.ConstDecl:
			syntax.Inspect(d, func(n syntax.Node) bool {
				if n == target {
					inPos = true
					return false
				}
				return !inPos
			})
		case *syntax.FuncDecl:
			if len(d.TParamList) > 0 {
				syntax.Inspect(d, func(n syntax.Node) bool {
					if n == target {
						inPos = true
						return false
					}
					return !inPos
				})
			} else if d.Body != nil {
				syntax.Inspect(d.Body, func(n syntax.Node) bool {
					switch n.(type) {
					case *syntax.ConstIfStmt, *syntax.ConstForStmt, *syntax.ConstSwitchStmt:
						syntax.Inspect(n, func(m syntax.Node) bool {
							if m == target {
								inPos = true
								return false
							}
							return !inPos
						})
						return false
					}
					return !inPos
				})
			}
		}
		if inPos {
			return true
		}
	}
	return false
}

func (s *nextScan) matchReflectQueryCall(f *syntax.File, call *syntax.CallExpr, pkgs map[*types2.PkgName]*syntax.ImportDecl, qual string) (nextReflectEvent, bool) {
	var zero nextReflectEvent
	if len(call.ArgList) != 0 || call.HasDots {
		return zero, false
	}
	sel, ok := unwrapParen(call.Fun).(*syntax.SelectorExpr)
	if !ok || sel.Sel == nil {
		return zero, false
	}
	comptimeFn := ""
	needStruct := false
	needArray := false
	wrapUintptr := false
	switch sel.Sel.Value {
	case "Name":
		comptimeFn = "TypeName"
	case "String":
		comptimeFn = "TypeString"
	case "PkgPath":
		comptimeFn = "PkgPath"
	case "Comparable":
		comptimeFn = "Comparable"
	case "NumField":
		comptimeFn = "NumField"
		needStruct = true
	case "Size":
		if !nextInComptimeLayoutPos(f, call) {
			return zero, false
		}
		comptimeFn = "SizeOf"
		wrapUintptr = true
	case "Align":
		if !nextInComptimeLayoutPos(f, call) {
			return zero, false
		}
		comptimeFn = "AlignOf"
	case "Len":
		if !nextInComptimeLayoutPos(f, call) {
			return zero, false
		}
		comptimeFn = "Len"
		needArray = true
	default:
		return zero, false
	}
	rcall, ok := unwrapParen(sel.X).(*syntax.CallExpr)
	if !ok || rcall.HasDots {
		return zero, false
	}
	pkg, targText, targType, ok := s.extractStaticReflectTarget(f, rcall, pkgs)
	if !ok {
		return zero, false
	}
	if s.nameShadowedAt(f, call.Pos(), qual) {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if wrapUintptr && s.nameShadowedAt(f, call.Pos(), "uintptr") {
		return nextReflectEvent{call: call, pkg: pkg}, true
	}
	if needStruct {
		if _, isTP := types2.Unalias(targType).(*types2.TypeParam); !isTP {
			if _, isSt := targType.Underlying().(*types2.Struct); !isSt {
				return nextReflectEvent{call: call, pkg: pkg}, true
			}
		}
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
	}
	return nextReflectEvent{
		call:     call,
		pkg:      pkg,
		start:    start,
		end:      end,
		trailing: trailing,
		rep:      rep,
		eligible: true,
	}, true
}

func (s *nextScan) extractStaticReflectTarget(f *syntax.File, rcall *syntax.CallExpr, pkgs map[*types2.PkgName]*syntax.ImportDecl) (*types2.PkgName, string, types2.Type, bool) {
	// Case 1: reflect.TypeFor[T]()
	if idx, ok := unwrapParen(rcall.Fun).(*syntax.IndexExpr); ok && len(rcall.ArgList) == 0 {
		sel, ok := unwrapParen(idx.X).(*syntax.SelectorExpr)
		if !ok || sel.Sel.Value != "TypeFor" {
			return nil, "", nil, false
		}
		qn, ok := sel.X.(*syntax.Name)
		if !ok {
			return nil, "", nil, false
		}
		pn, ok := s.info.Uses[qn].(*types2.PkgName)
		if !ok || pkgs[pn] == nil {
			return nil, "", nil, false
		}
		targs := syntax.UnpackListExpr(idx.Index)
		if len(targs) != 1 {
			return nil, "", nil, false
		}
		targType := s.info.TypeOf(targs[0])
		if targType == nil {
			return nil, "", nil, false
		}
		ts, okS := s.startOf(targs[0])
		te, okE := s.endOf(targs[0])
		if !okS || !okE {
			return nil, "", nil, false
		}
		return pn, strings.TrimSpace(string(s.src[ts:te])), targType, true
	}
	// Case 2: reflect.TypeOf(pureConcreteExpr)
	sel, ok := unwrapParen(rcall.Fun).(*syntax.SelectorExpr)
	if !ok || sel.Sel.Value != "TypeOf" || len(rcall.ArgList) != 1 {
		return nil, "", nil, false
	}
	qn, ok := sel.X.(*syntax.Name)
	if !ok {
		return nil, "", nil, false
	}
	pn, ok := s.info.Uses[qn].(*types2.PkgName)
	if !ok || pkgs[pn] == nil {
		return nil, "", nil, false
	}
	arg := unwrapParen(rcall.ArgList[0])
	if !nextIsPureExpr(arg) {
		return nil, "", nil, false
	}
	argType := s.info.TypeOf(arg)
	if argType == nil || types2.IsInterface(argType) {
		return nil, "", nil, false
	}
	if b, ok := argType.(*types2.Basic); ok && b.Info()&types2.IsUntyped != 0 {
		argType = types2.Default(argType)
	}
	spelled, ok := s.spellNextType(f, arg.Pos(), argType)
	if !ok {
		return nil, "", nil, false
	}
	return pn, spelled, argType, true
}

func nextIsPureExpr(e syntax.Expr) bool {
	switch e := unwrapParen(e).(type) {
	case *syntax.Name:
		return e.Value != "nil"
	case *syntax.BasicLit:
		return true
	case *syntax.Operation:
		if (e.Op == syntax.And || e.Op == syntax.Add || e.Op == syntax.Sub) && e.Y == nil {
			return nextIsPureExpr(e.X)
		}
	case *syntax.CompositeLit:
		for _, el := range e.ElemList {
			if kv, ok := el.(*syntax.KeyValueExpr); ok {
				if !nextIsPureExpr(kv.Value) {
					return false
				}
				continue
			}
			if !nextIsPureExpr(el) {
				return false
			}
		}
		return true
	}
	return false
}

func (s *nextScan) spellNextType(f *syntax.File, pos syntax.Pos, t types2.Type) (string, bool) {
	switch u := types2.Unalias(t).(type) {
	case *types2.Basic:
		if u.Info()&types2.IsUntyped != 0 || u.Kind() == types2.Invalid || u.Kind() == types2.UnsafePointer {
			return "", false
		}
		name := types2.Typ[u.Kind()].Name()
		if s.nameShadowedAt(f, pos, name) {
			return "", false
		}
		return name, true
	case *types2.Pointer:
		elem, ok := s.spellNextType(f, pos, u.Elem())
		if !ok {
			return "", false
		}
		return "*" + elem, true
	case *types2.Slice:
		elem, ok := s.spellNextType(f, pos, u.Elem())
		if !ok {
			return "", false
		}
		return "[]" + elem, true
	case *types2.Array:
		elem, ok := s.spellNextType(f, pos, u.Elem())
		if !ok {
			return "", false
		}
		return fmt.Sprintf("[%d]%s", u.Len(), elem), true
	case *types2.Map:
		k, okK := s.spellNextType(f, pos, u.Key())
		v, okV := s.spellNextType(f, pos, u.Elem())
		if !okK || !okV {
			return "", false
		}
		return "map[" + k + "]" + v, true
	case *types2.TypeParam:
		name := u.Obj().Name()
		if scope := s.innermostScope(f, pos); scope != nil {
			if found := scope.LookupParent(name, pos); found == u.Obj() {
				return name, true
			}
		}
		return "", false
	case *types2.Named:
		if u.TypeArgs().Len() > 0 {
			return "", false
		}
		obj := u.Obj()
		if obj == nil {
			return "", false
		}
		if obj.Pkg() == nil {
			if s.nameShadowedAt(f, pos, obj.Name()) {
				return "", false
			}
			return obj.Name(), true
		}
		if scope := s.innermostScope(f, pos); scope != nil {
			found := scope.LookupParent(obj.Name(), pos)
			if found == obj {
				return obj.Name(), true
			}
		}
		for _, decl := range f.DeclList {
			imp, ok := decl.(*syntax.ImportDecl)
			if !ok {
				continue
			}
			pn := s.info.PkgNameOf(imp)
			if pn != nil && pn.Imported() == obj.Pkg() && pn.Name() != "." && pn.Name() != "_" && !s.nameShadowedAt(f, pos, pn.Name()) {
				return pn.Name() + "." + obj.Name(), true
			}
		}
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

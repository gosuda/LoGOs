// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

type unionCaseAliases struct {
	byObject map[caseAliasTarget]string
	names    map[string]bool
	after    map[syntax.Stmt][]syntax.Stmt
	entry    map[*syntax.BlockStmt][]syntax.Stmt
}

type caseAliasTarget struct {
	obj   *types2.TypeName
	whole string
}

func embeddedCaseTarget(t types2.Type, qualify types2.Qualifier, shadowed func(*types2.TypeName) bool) (caseAliasTarget, bool) {
	var anchor *types2.TypeName
	typeObjectsAllow(t, func(obj types2.Object) bool {
		field, ok := obj.(*types2.Var)
		if !ok || !field.Embedded() {
			return true
		}
		typ := field.Type()
		if ptr, ok := typ.(*types2.Pointer); ok {
			typ = ptr.Elem()
		}
		var name *types2.TypeName
		if named, ok := typ.(interface{ Obj() *types2.TypeName }); ok {
			name = named.Obj()
		} else {
			name, _ = types2.Universe.Lookup(field.Name()).(*types2.TypeName)
		}
		if name != nil && shadowed(name) {
			anchor = name
			return false
		}
		return true
	})
	if anchor == nil {
		return caseAliasTarget{}, false
	}
	text := types2.LogosTypeStringWithNames(t, qualify, func(obj *types2.TypeName) string {
		if pkg := obj.Pkg(); pkg != nil && obj.Parent() != pkg.Scope() {
			if anchor.Pkg() == nil || anchor.Parent() == anchor.Pkg().Scope() || anchor.Pos().Cmp(obj.Pos()) < 0 {
				anchor = obj
			}
		}
		return ""
	})
	return caseAliasTarget{obj: anchor, whole: text}, true
}

func (target caseAliasTarget) decl(name string, pos syntax.Pos, qualify types2.Qualifier) (*syntax.TypeDecl, string) {
	if target.whole == "" {
		return caseTypeAliasDecl(target.obj, name, pos, qualify)
	}
	decl := at(&syntax.TypeDecl{Alias: true, Name: nameOf(pos, name), Type: mustTypeExprAt(target.whole, pos)}, pos)
	return decl, "type " + name + " = " + target.whole
}

func spellableUnionCase(t types2.Type, pkg *types2.Package) types2.Type {
	var owner *types2.Package
	ok := typeObjectsAllow(t, func(obj types2.Object) bool {
		if spellableObject(obj, pkg) {
			return true
		}
		if name, ok := obj.(*types2.TypeName); ok {
			return exportedUnionCaseAlias(name) != ""
		}
		owner = obj.Pkg()
		return false
	})
	if ok {
		return t
	}
	if owner == nil {
		return nil
	}
	scope := owner.Scope()
	for _, name := range scope.Names() {
		obj, ok := scope.Lookup(name).(*types2.TypeName)
		if !ok || !obj.Exported() || !obj.IsAlias() {
			continue
		}
		if alias, ok := obj.Type().(*types2.Alias); ok && alias.TypeParams().Len() == 0 && types2.Identical(alias, t) {
			return alias
		}
	}
	return nil
}

func (fl *fileLower) unionCaseType(t types2.Type, pos syntax.Pos) (syntax.Expr, string, bool) {
	if spell := spellableUnionCase(t, fl.pkg.tpkg); spell != nil {
		t = spell
	} else {
		if ownedTypeBridge != nil {
			return ownedTypeBridge(fl, t, pos)
		}
		return nil, "", false
	}
	scope := fl.sortedScopeAt(pos)
	shadowed := func(obj *types2.TypeName) bool {
		return (obj.Pkg() == nil || obj.Pkg().Path() == fl.pkg.tpkg.Path()) && (scope == nil || scope.LookupParent(obj.Name(), pos) != types2.Object(obj))
	}
	if target, ok := embeddedCaseTarget(t, fl.caseTypeQualifier, shadowed); ok {
		text := fl.captureCaseTypeName(target)
		return nameOf(pos, text), text, true
	}
	qualify := func(pkg *types2.Package) string { return fl.caseTypeQualifierAt(pkg, scope, pos) }
	text := types2.LogosTypeStringWithNames(t, qualify, func(obj *types2.TypeName) string {
		if pkg := obj.Pkg(); pkg != nil && pkg.Path() != fl.pkg.tpkg.Path() {
			if alias := exportedUnionCaseAlias(obj); alias != "" {
				return qualify(pkg) + "." + alias
			}
			return ""
		}
		if !shadowed(obj) {
			return ""
		}
		return fl.captureCaseTypeName(caseAliasTarget{obj: obj})
	})
	return mustTypeExprAt(text, pos), text, true
}

func (fl *fileLower) caseTypeQualifier(pkg *types2.Package) string {
	if pkg == fl.pkg.tpkg || pkg.Path() == fl.pkg.tpkg.Path() {
		return ""
	}
	return fl.synthQualifier(pkg)
}

func (fl *fileLower) caseTypeQualifierAt(pkg *types2.Package, scope *types2.Scope, pos syntax.Pos) string {
	return fl.unshadowedQualifier(pkg, fl.caseTypeQualifier(pkg), scope, pos)
}

func (fl *fileLower) unshadowedQualifier(pkg *types2.Package, q string, scope *types2.Scope, pos syntax.Pos) string {
	if q == "" || scope == nil {
		return q
	}
	got := scope.LookupParent(q, pos)
	if got == nil {
		return q
	}
	if imp, ok := got.(*types2.PkgName); ok && imp.Imported().Path() == pkg.Path() {
		return q
	}
	reg := fl.getGenImports()
	if alt := reg.caseQual[pkg.Path()]; alt != "" {
		return alt
	}
	if reg.caseQual == nil {
		reg.caseQual = make(map[string]string)
		syntax.Inspect(fl.file, func(n syntax.Node) bool {
			if name, ok := n.(*syntax.Name); ok {
				reg.used[name.Value] = true
			}
			return true
		})
	}
	for {
		fl.pkg.siteSeq++
		q = fmt.Sprintf("_logos_case_import%d", fl.pkg.siteSeq)
		if !reg.used[q] && fl.pkg.tpkg.Scope().Lookup(q) == nil {
			break
		}
	}
	reg.used[q] = true
	reg.caseQual[pkg.Path()] = q
	reg.caseOrder = append(reg.caseOrder, ctEjectImport{q, pkg.Path()})
	return q
}

func (fl *fileLower) captureCaseTypeName(target caseAliasTarget) string {
	if fl.caseAliases == nil {
		fl.caseAliases = &unionCaseAliases{byObject: make(map[caseAliasTarget]string), names: fl.cfNamesInUse(nil)}
	}
	aliases := fl.caseAliases
	if name := aliases.byObject[target]; name != "" {
		return name
	}
	var name string
	for {
		fl.pkg.siteSeq++
		name = fmt.Sprintf("_logos_case_type%d", fl.pkg.siteSeq)
		if !aliases.names[name] && fl.pkg.tpkg.Scope().Lookup(name) == nil {
			break
		}
	}
	aliases.names[name] = true
	aliases.byObject[target] = name
	fl.emitCaseTypeAlias(target, name)
	return name
}

func (fl *fileLower) emitCaseTypeAlias(target caseAliasTarget, name string) {
	obj := target.obj
	pos := fl.file.Pos()
	if obj.Pkg() == fl.pkg.tpkg && obj.Parent() != obj.Pkg().Scope() {
		pos = obj.Pos()
	}
	decl, text := target.decl(name, pos, fl.caseTypeQualifier)
	pkg := obj.Pkg()
	if pkg == nil || obj.Parent() == pkg.Scope() {
		fl.file.DeclList = append(fl.file.DeclList, decl)
		fl.add(fl.orig, fl.orig, "\n"+text+"\n")
		return
	}
	fl.placeLocalCaseAlias(obj, decl, text)
}

func caseTypeAliasDecl(obj *types2.TypeName, name string, pos syntax.Pos, qualify types2.Qualifier) (*syntax.TypeDecl, string) {
	target := obj.Name()
	pkg := obj.Pkg()
	if pkg != nil {
		if q := qualify(pkg); q != "" {
			target = q + "." + target
		}
	}
	decl := at(&syntax.TypeDecl{Alias: true, Name: nameOf(pos, name)}, pos)
	params, args := caseAliasParams(obj, pos, qualify)
	decl.TParamList = params
	var signature string
	if len(params) != 0 {
		items := make([]string, len(params))
		for i, param := range params {
			items[i] = param.Name.Value + " " + syntax.String(param.Type)
		}
		signature = "[" + strings.Join(items, ", ") + "]"
		target += "[" + strings.Join(args, ", ") + "]"
	}
	decl.Type = mustTypeExprAt(target, pos)
	return decl, "type " + name + signature + " = " + target
}

func caseAliasParams(obj *types2.TypeName, pos syntax.Pos, qualify types2.Qualifier) ([]*syntax.Field, []string) {
	generic, ok := obj.Type().(interface{ TypeParams() *types2.TypeParamList })
	if !ok || generic.TypeParams().Len() == 0 {
		return nil, nil
	}
	params := generic.TypeParams()
	names := make(map[*types2.TypeName]string, params.Len())
	args := make([]string, params.Len())
	for i := range args {
		args[i] = fmt.Sprintf("_logos_arg%d", i)
		names[params.At(i).Obj()] = args[i]
	}
	fields := make([]*syntax.Field, params.Len())
	for i, name := range args {
		text := types2.LogosTypeStringWithNames(params.At(i).Constraint(), qualify, func(obj *types2.TypeName) string { return names[obj] })
		fields[i] = at(&syntax.Field{Name: nameOf(pos, name), Type: mustTypeExprAt(text, pos)}, pos)
	}
	return fields, args
}

func (fl *fileLower) placeLocalCaseAlias(obj *types2.TypeName, decl *syntax.TypeDecl, text string) {
	aliases := fl.caseAliases
	if _, param := obj.Type().(*types2.TypeParam); param {
		var body *syntax.BlockStmt
		syntax.Inspect(fl.file, func(n syntax.Node) bool {
			if fn, ok := n.(*syntax.FuncDecl); ok && fl.pkg.info.Scopes[fn.Type] == obj.Parent() {
				body = fn.Body
			}
			return body == nil
		})
		if body != nil {
			pos := body.Pos()
			if aliases.entry == nil {
				aliases.entry = make(map[*syntax.BlockStmt][]syntax.Stmt)
			}
			aliases.entry[body] = append(aliases.entry[body], at(&syntax.DeclStmt{DeclList: []syntax.Decl{decl}}, pos))
			off := fl.off(pos) + len("{")
			fl.add(off, off, "\n"+text+";\n")
			return
		}
	} else if anchor := caseAliasAnchor(fl.file, obj, fl.pkg.info); anchor != nil {
		if aliases.after == nil {
			aliases.after = make(map[syntax.Stmt][]syntax.Stmt)
		}
		pos := syntax.StartPos(anchor)
		aliases.after[anchor] = append(aliases.after[anchor], at(&syntax.DeclStmt{DeclList: []syntax.Decl{decl}}, pos))
		off := stmtEnd(fl.src, fl.off(pos))
		fl.add(off, off, "\n"+text)
		return
	}
	base.Fatalf("logos: cannot capture local union case type %s", obj.Name())
}

func (aliases *unionCaseAliases) insertAfterAliases(list []syntax.Stmt, prefix []syntax.Stmt) []syntax.Stmt {
	out := prefix
	for i, stmt := range list {
		after := aliases.after[stmt]
		if out == nil && after != nil {
			out = append(make([]syntax.Stmt, 0, len(list)+len(after)), list[:i]...)
		}
		if out != nil {
			out = append(out, stmt)
			out = append(out, after...)
		}
	}
	if out == nil {
		return list
	}
	return out
}

func (fl *fileLower) insertLocalCaseAliases() {
	if fl.caseAliases == nil || len(fl.caseAliases.after)+len(fl.caseAliases.entry) == 0 {
		return
	}
	aliases := fl.caseAliases
	aliases.visitLists(fl.file, func(list *[]syntax.Stmt, prefix []syntax.Stmt) { *list = aliases.insertAfterAliases(*list, prefix) })
	aliases.after = nil
	aliases.entry = nil
}

func (aliases *unionCaseAliases) visitLists(root syntax.Node, visit func(*[]syntax.Stmt, []syntax.Stmt)) {
	syntax.Inspect(root, func(n syntax.Node) bool {
		switch n := n.(type) {
		case *syntax.ConstSwitchStmt:
			for _, clause := range n.Cases {
				visit(&clause.Body, nil)
			}
		case *syntax.BlockStmt:
			visit(&n.List, aliases.entry[n])
		case *syntax.CaseClause:
			visit(&n.Body, nil)
		case *syntax.CommClause:
			visit(&n.Body, nil)
		}
		return true
	})
}

func (p *ctEjectPrinter) caseTypeText(t types2.Type, facts *types2.Info) string {
	shadowed := func(obj *types2.TypeName) bool {
		if !p.locals[obj.Name()] {
			return false
		}
		pkg := obj.Pkg()
		if pkg == nil || obj.Parent() == pkg.Scope() {
			return pkg == nil || pkg.Path() == p.consumer.Path()
		}
		if facts != nil {
			for _, other := range facts.Defs {
				if other != nil && other != types2.Object(obj) && other.Name() == obj.Name() {
					return true
				}
			}
		}
		return false
	}
	if target, ok := embeddedCaseTarget(t, p.qualify, shadowed); ok {
		return p.captureCtCaseTypeName(target, facts)
	}
	return types2.LogosTypeStringWithNames(t, p.qualify, func(obj *types2.TypeName) string {
		if name := p.builtinTypeName(obj); name != "" {
			return name
		}
		if alias := exportedUnionCaseAlias(obj); alias != "" && obj.Pkg().Path() != p.consumer.Path() {
			return p.qualify(obj.Pkg()) + "." + alias
		}
		if !shadowed(obj) {
			return ""
		}
		return p.captureCtCaseTypeName(caseAliasTarget{obj: obj}, facts)
	})
}

func (p *ctEjectPrinter) captureCtCaseTypeName(target caseAliasTarget, facts *types2.Info) string {
	aliases := p.caseAliases
	if aliases == nil {
		p.caseAliases = &unionCaseAliases{
			byObject: make(map[caseAliasTarget]string),
			after:    make(map[syntax.Stmt][]syntax.Stmt),
		}
		aliases = p.caseAliases
	}
	if name := aliases.byObject[target]; name != "" {
		return name
	}
	if p.taken == nil {
		p.taken = make(map[string]bool)
	}
	var name string
	for i := len(aliases.byObject) + 1; ; i++ {
		name = fmt.Sprintf("%s_case_type%d", p.own, i)
		if !p.taken[name] && !p.locals[name] && p.consumer.Scope().Lookup(name) == nil {
			break
		}
	}
	p.taken[name] = true
	aliases.byObject[target] = name
	obj := target.obj
	decl, text := target.decl(name, obj.Pos(), p.qualify)
	if obj.Pkg() == nil || obj.Parent() == obj.Pkg().Scope() {
		p.text.WriteString("\n\n" + text)
		return name
	}
	p.placeCtCaseAlias(obj, decl, facts)
	return name
}

func (p *ctEjectPrinter) placeCtCaseAlias(obj *types2.TypeName, decl *syntax.TypeDecl, facts *types2.Info) {
	for _, root := range p.caseRoots {
		anchor := caseAliasAnchor(root, obj, facts)
		if anchor == nil {
			continue
		}
		if p.caseAliases.after == nil {
			p.caseAliases.after = make(map[syntax.Stmt][]syntax.Stmt)
		}
		p.caseAliases.after[anchor] = append(p.caseAliases.after[anchor], at(&syntax.DeclStmt{DeclList: []syntax.Decl{decl}}, anchor.Pos()))
		return
	}
	base.Fatalf("logos: cannot capture prepared union case type %s", obj.Name())
}

func caseAliasAnchor(root syntax.Node, obj *types2.TypeName, info *types2.Info) syntax.Stmt {
	parents := cfParents(root)
	for node, parent := range parents {
		decl, ok := node.(*syntax.TypeDecl)
		if !ok || info == nil || info.Defs[decl.Name] != types2.Object(obj) {
			continue
		}
		stmt, ok := parent.(*syntax.DeclStmt)
		if !ok {
			continue
		}
		var anchor syntax.Stmt = stmt
		for {
			label, ok := parents[anchor].(*syntax.LabeledStmt)
			if !ok {
				break
			}
			anchor = label
		}
		return anchor
	}
	return nil
}

func (p *ctEjectPrinter) insertCtCaseAliases() func() {
	aliases := p.caseAliases
	if aliases == nil {
		return func() {}
	}
	var restores []func()
	for _, root := range p.caseRoots {
		aliases.visitLists(root, func(list *[]syntax.Stmt, prefix []syntax.Stmt) {
			updated := aliases.insertAfterAliases(*list, prefix)
			if len(updated) == len(*list) {
				return
			}
			original := *list
			restores = append(restores, func() {
				*list = original
			})
			*list = updated
		})
	}
	return func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
	}
}

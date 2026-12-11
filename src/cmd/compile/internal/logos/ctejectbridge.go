// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/ejectpath"
	"cmd/internal/logosowned"
)

func (p *ctEjectPrinter) rejectImport(pos syntax.Pos, path string) {
	if p.visibilityErr == nil {
		p.visibilityErr = &CtEjectRefusal{pos, fmt.Sprintf("[portability::eject_import_visibility] comptime instance %s (%s) cannot import package %s from %s", p.origin.FullName(), p.own, path, p.importPath)}
	}
}

type ctEjectCallee struct {
	fn    *types2.Func
	name  string
	sig   *types2.Signature
	targs *types2.TypeList
}

func (p *ctEjectPrinter) bridgeExpr(expr syntax.Expr, facts *types2.Info) string {
	name := ctEjectCalleeName(expr, facts)
	if name == nil {
		return ""
	}
	fn, ok := facts.Uses[name].(*types2.Func)
	if !ok || fn.Pkg() == nil || fn.Parent() != fn.Pkg().Scope() || p.directReference(fn.Pkg(), fn.Exported()) {
		return ""
	}
	callee := ctEjectCallee{fn: fn, name: fn.Name(), sig: fn.Signature()}
	if inst, ok := facts.Instances[name]; ok {
		callee.sig, callee.targs = inst.Type.(*types2.Signature), inst.TypeArgs
	}
	return p.bridgeFunction(callee)
}

func ctEjectCalleeName(expr syntax.Expr, facts *types2.Info) *syntax.Name {
	if index, ok := expr.(*syntax.IndexExpr); ok {
		expr = index.X
	}
	switch expr := expr.(type) {
	case *syntax.Name:
		return expr
	case *syntax.SelectorExpr:
		qual, ok := expr.X.(*syntax.Name)
		if !ok {
			return nil
		}
		if _, ok := facts.Uses[qual].(*types2.PkgName); ok {
			return expr.Sel
		}
	}
	return nil
}

func (p *ctEjectPrinter) importAllowed(pkg *types2.Package) bool {
	return ejectpath.Remap(p.consumer.Path()) != ejectpath.Remap(pkg.Path()) &&
		ejectpath.ImportVisible(p.importPath, pkg.Path())
}

func (p *ctEjectPrinter) directReference(pkg *types2.Package, exported bool) bool {
	return pkg.Path() == p.consumer.Path() || exported && p.importAllowed(pkg)
}

func (p *ctEjectPrinter) bridgeFunction(callee ctEjectCallee) string {
	owner, dep := p.origin.Pkg(), callee.fn.Pkg()
	if !ctEjectWritable(owner) || !p.importAllowed(owner) || callee.sig.TypeParams().Len() != 0 {
		return ""
	}
	imports := map[string]bool{owner.Path(): true}
	for _, imp := range owner.Imports() {
		imports[imp.Path()] = ejectpath.ImportVisible(owner.Path(), imp.Path())
	}
	if !imports[dep.Path()] || !ctEjectNameable(callee.sig, owner, imports) {
		return ""
	}
	for i := range callee.targs.Len() {
		if !ctEjectNameable(callee.targs.At(i), owner, imports) {
			return ""
		}
	}
	return p.emitBridge(owner, callee)
}

func (p *ctEjectPrinter) emitBridge(owner *types2.Package, callee ctEjectCallee) string {
	qualify := func(pkg *types2.Package) string {
		if pkg.Path() == owner.Path() {
			return ""
		}
		return ownedOwnerImport(owner.Path(), pkg.Path())
	}
	target := callee.name
	if q := qualify(callee.fn.Pkg()); q != "" {
		target = q + "." + target
	}
	if callee.targs.Len() != 0 {
		var args []string
		for i := range callee.targs.Len() {
			args = append(args, types2.TypeString(callee.targs.At(i), qualify))
		}
		target += "[" + strings.Join(args, ", ") + "]"
	}
	signature := types2.TypeString(callee.sig, qualify)
	h := sha256.New()
	h.Write([]byte(target))
	h.Write([]byte{0})
	h.Write([]byte(signature))
	stem := fmt.Sprintf("LogosEject_%x", h.Sum(nil))
	name := stem
	for i := 1; owner.Scope().Lookup(name) != nil; i++ {
		name = fmt.Sprintf("%s_%d", stem, i)
	}
	source := fmt.Sprintf("package %s\nfunc %s() %s { return %s }\n", owner.Name(), name, signature, target)
	if !emitOwnedSource(owner.Path(), owner.Name(), "", source, ctEjectBridgeDeclarations(p.origin, callee.fn)) {
		p.rejectImport(p.origin.Pos(), callee.fn.Pkg().Path())
		return ""
	}
	return p.alias(owner) + "." + name + "()"
}

func ctEjectBridgeDeclarations(fns ...*types2.Func) []logosowned.Declaration {
	var decls []logosowned.Declaration
	for _, fn := range fns {
		base := fn.Pos().FileBase()
		if base == nil {
			continue
		}
		if file := ownedDeclBasename(base.Filename()); file != "" {
			decls = append(decls, logosowned.Declaration{Owner: fn.Pkg().Path(), File: file})
		}
	}
	return decls
}

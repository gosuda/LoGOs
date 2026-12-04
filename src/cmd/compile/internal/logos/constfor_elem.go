// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"

	"cmd/compile/internal/base"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

// cfElemBridge names the element type of one comptime.Elem form whose
// element has no source spelling in this package: an exported array type
// of another package whose element type that package keeps unexported.
// The copy text names the element by a reserved placeholder that the copy
// check binds to the checked type, the native check resolves the
// placeholder through an owned-type descriptor rooted at a type it can
// name, and the ejected text names an alias that an owned request
// declares in the package that defines the element.
type cfElemBridge struct {
	typ   types2.Type
	desc  types2.LogosOwnedType
	eject string
}

// cfBridgeElem returns the placeholder that stands for the element type
// of the comptime.Elem form n in a const for copy.
func (fl *fileLower) cfBridgeElem(n *syntax.IndexExpr, info *types2.Info) (string, bool) {
	typ := info.TypeOf(n)
	desc, ok := fl.cfElemDesc(n, info)
	if !ok {
		return "", false
	}
	var eject string
	if base.LogosEject != "" {
		if eject, ok = fl.cfElemEjectName(typ, n.Pos()); !ok {
			return "", false
		}
	}
	name := ownedNativePlaceholder(fl, "Elem")
	if fl.cfElems == nil {
		fl.cfElems = make(map[string]*cfElemBridge)
	}
	fl.cfElems[name] = &cfElemBridge{typ: typ, desc: desc, eject: eject}
	return name, true
}

// cfElemDesc returns the descriptor that reaches the element type of the
// comptime.Elem form n from a root the native check can name. A nested
// form may stand inside parentheses and const views: its descriptor
// reaches the container, and the checked type of the whole argument
// chooses the element step.
func (fl *fileLower) cfElemDesc(n *syntax.IndexExpr, info *types2.Info) (types2.LogosOwnedType, bool) {
	x := syntax.Unparen(n.Index)
	t := info.TypeOf(x)
	if desc, ok := fl.cfElemRoot(x.Pos(), cfUnwrapType(t)); ok {
		return cfArrayElemDesc(desc, cfUnwrapType(t))
	}
	inner, ok := cfUnwrapTypeExpr(x).(*syntax.IndexExpr)
	if !ok || !cfComptimeElem(inner, info) {
		return types2.LogosOwnedType{}, false
	}
	desc, ok := fl.cfElemDesc(inner, info)
	if !ok {
		return desc, false
	}
	return cfArrayElemDesc(desc, t)
}

// cfUnwrapTypeExpr removes the parentheses and const views around the
// type expression x, the wrappers that comptime.Elem sees through.
func cfUnwrapTypeExpr(x syntax.Expr) syntax.Expr {
	for {
		switch w := x.(type) {
		case *syntax.ParenExpr:
			x = w.X
		case *syntax.ConstType:
			x = w.Elem
		default:
			return x
		}
	}
}

// cfElemRoot names the container type t for the native check: an exported
// type of another package by its object, any other spellable type by a
// witness nil pointer to it, since a witness is a value.
func (fl *fileLower) cfElemRoot(pos syntax.Pos, t types2.Type) (types2.LogosOwnedType, bool) {
	if named, ok := t.(*types2.Named); ok && named.TypeArgs().Len() == 0 {
		obj := named.Obj()
		if pkg := obj.Pkg(); pkg != nil && pkg != fl.pkg.tpkg && obj.Exported() && pkg.Scope().Lookup(obj.Name()) == obj {
			return types2.LogosOwnedFactory(pkg.Path(), obj.Name()), true
		}
	}
	spelled, ok := fl.spellLowered(t)
	if !ok {
		return types2.LogosOwnedType{}, false
	}
	witness, ok := parseExprAt("(*"+spelled+")(nil)", pos)
	if !ok {
		return types2.LogosOwnedType{}, false
	}
	return types2.LogosOwnedWitness(witness, types2.LogosOwnedStep{Kind: types2.LogosOwnedPointerElem}), true
}

// cfArrayElemDesc extends desc, which reaches t, to the element of the
// array that t names. Const views and read-only wrappers have no lowered
// form, so they add no step.
func cfArrayElemDesc(desc types2.LogosOwnedType, t types2.Type) (types2.LogosOwnedType, bool) {
	path := slices.Clone(desc.Path)
	for {
		switch u := t.(type) {
		case *types2.ConstView:
			t = u.Elem
		case *types2.ReadonlyDescendants:
			t = u.Elem
		case *types2.Alias:
			path = append(path, types2.LogosOwnedStep{Kind: types2.LogosOwnedUnderlying})
			t = types2.Unalias(u)
		case *types2.Named:
			path = append(path, types2.LogosOwnedStep{Kind: types2.LogosOwnedUnderlying})
			t = u.Underlying()
		case *types2.Array:
			desc.Path = append(path, types2.LogosOwnedStep{Kind: types2.LogosOwnedArrayElem})
			return desc, true
		default:
			return types2.LogosOwnedType{}, false
		}
	}
}

// cfUnwrapType removes aliases, const views and read-only wrappers.
func cfUnwrapType(t types2.Type) types2.Type {
	for {
		switch u := t.(type) {
		case *types2.Alias:
			t = types2.Unalias(u)
		case *types2.ConstView:
			t = u.Elem
		case *types2.ReadonlyDescendants:
			t = u.Elem
		default:
			return t
		}
	}
}

// cfElemEjectName requests an alias of the element type typ in the package
// that declares the parts of typ this package cannot spell, its unexported
// type names, struct fields and interface methods, and returns the
// qualified alias for the ejected text. That package cannot import this
// one, so a type name or unexported member of this package leaves no
// package that can declare the alias, and so do parts of several packages.
// Exported fields and methods name the same member in every package.
func (fl *fileLower) cfElemEjectName(typ types2.Type, pos syntax.Pos) (string, bool) {
	elem := cfUnwrapType(typ)
	var owner *types2.Package
	ok := typeObjectsAllow(elem, func(obj types2.Object) bool {
		pkg := obj.Pkg()
		_, name := obj.(*types2.TypeName)
		switch {
		case pkg == fl.pkg.tpkg && (name || !obj.Exported()):
			return false
		case spellableObject(obj, fl.pkg.tpkg):
			return true
		}
		if owner == nil {
			owner = pkg
		}
		return pkg == owner
	})
	if !ok || owner == nil {
		return "", false
	}
	rhs := types2.TypeString(elem, func(p *types2.Package) string {
		if p == owner {
			return ""
		}
		return ownedOwnerImport(owner.Path(), p.Path())
	})
	sum := sha256.Sum256([]byte(owner.Path() + "\x00" + rhs + "\x00Elem"))
	alias := "LogosOwned_" + hex.EncodeToString(sum[:])
	decls, ok := ownedDeclsForTypes(elem)
	if !ok || !fl.emitOwnedRequest(owner.Path(), owner.Name(), "package "+owner.Name()+"\ntype "+alias+" = "+rhs+"\n", decls) {
		return "", false
	}
	q := fl.ensureEjectImport(owner.Path(), pos)
	if q == "" {
		return "", false
	}
	return q + "." + alias, true
}

// cfElemTypes returns the copy-check binding of every placeholder.
func (fl *fileLower) cfElemTypes() map[string]types2.Type {
	if len(fl.cfElems) == 0 {
		return nil
	}
	out := make(map[string]types2.Type, len(fl.cfElems))
	for name, b := range fl.cfElems {
		out[name] = b.typ
	}
	return out
}

// ejectCfElems replaces, in the ejected text only, each placeholder of a
// freshly adopted copy with the alias its owned request declares.
func (fl *fileLower) ejectCfElems(roots []syntax.Stmt) {
	if len(fl.cfElems) == 0 || base.LogosEject == "" {
		return
	}
	for _, root := range roots {
		syntax.Inspect(root, func(n syntax.Node) bool {
			if name, ok := n.(*syntax.Name); ok {
				if b := fl.cfElems[name.Value]; b != nil {
					start := offAt(fl.start, name.Pos())
					fl.add(start, start+len(name.Value), b.eject)
				}
			}
			return true
		})
	}
}

// eachCfElem calls f for every placeholder left in the lowered file.
func (fl *fileLower) eachCfElem(f func(*syntax.Name, *cfElemBridge)) {
	if len(fl.cfElems) == 0 {
		return
	}
	syntax.Inspect(fl.file, func(n syntax.Node) bool {
		if name, ok := n.(*syntax.Name); ok {
			if b := fl.cfElems[name.Value]; b != nil {
				f(name, b)
			}
		}
		return true
	})
}

// registerCfElems binds every placeholder left in the lowered file to its
// owned-type descriptor for the native check.
func (fl *fileLower) registerCfElems() {
	fl.eachCfElem(func(name *syntax.Name, b *cfElemBridge) {
		RegisterOwnedNode(name, b.desc)
	})
}

// cfWitnessNames returns the package qualifiers that the witnesses of the
// placeholders left in the lowered file spell. The native check evaluates
// those witnesses, so their imports stay in the native file; the ejected
// text names aliases instead and needs none of them.
func (fl *fileLower) cfWitnessNames() map[string]bool {
	var used map[string]bool
	fl.eachCfElem(func(_ *syntax.Name, b *cfElemBridge) {
		if b.desc.Witness == nil {
			return
		}
		syntax.Inspect(b.desc.Witness, func(n syntax.Node) bool {
			if sel, ok := n.(*syntax.SelectorExpr); ok {
				if x, ok := sel.X.(*syntax.Name); ok {
					if used == nil {
						used = make(map[string]bool)
					}
					used[x.Value] = true
				}
			}
			return true
		})
	})
	return used
}

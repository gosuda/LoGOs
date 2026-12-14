// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package facts

import (
	"fmt"
	"slices"

	"cmd/compile/internal/types2"
)

func writeOpts(pkg *types2.Package, f *Facts) {
	if pkg == nil || pkg.Scope() == nil {
		return
	}
	emit := func(object, path string) {
		f.Opts = appendUnique(f.Opts, PathFact{Object: object, Path: path})
	}
	eachExportedSig(pkg, func(object string, sig *types2.Signature) {
		walkSigQuals(sig, object, emit, nil)
	})
	eachExportedNamed(pkg, func(name string, named *types2.Named) {
		walkNamedQuals(name, named, emit, nil)
		switch named.Underlying().(type) {
		case *types2.Array, *types2.Slice, *types2.Map, *types2.Pointer:
			if CollectionBase(named).Obj().Pkg() != pkg {
				for path, elem := range DefaultElements(named.Underlying()) {
					writeElementOpts(f, name, path, elem, nil)
				}
			}
		}
	})
	eachExportedVar(pkg, func(object string, v *types2.Var) {
		walkQualType(v.Type(), []string{"V"}, object, emit, nil, make(map[types2.Type]bool))
	})
	eachExportedAlias(pkg, func(name string, rhs types2.Type) {
		walkAliasQuals(name, rhs, emit, nil)
	})
}

func walkSigQuals(sig *types2.Signature, object string, emitOpt, emitConst func(string, string)) {
	if params := sig.Params(); params != nil {
		for i := range params.Len() {
			v := params.At(i)
			if v == nil {
				continue
			}
			walkQualType(v.Type(), []string{fmt.Sprintf("P%d", i)}, object, emitOpt, emitConst, make(map[types2.Type]bool))
		}
	}
	if results := sig.Results(); results != nil {
		for i := range results.Len() {
			v := results.At(i)
			if v == nil {
				continue
			}
			walkQualType(v.Type(), []string{fmt.Sprintf("R%d", i)}, object, emitOpt, emitConst, make(map[types2.Type]bool))
		}
	}
}

func walkNamedQuals(name string, named *types2.Named, emitOpt, emitConst func(string, string)) {
	u := named.Underlying()
	if tuple, ok := u.(*types2.LogosTuple); ok {
		u = tuple.Underlying()
	}
	if opt, ok := unaliasAs[*types2.Option](u); ok {
		// A defined option type owns its option: record it on the
		// declaration with the root marker so the overlay restores the
		// underlying option there. Variable facts then keep pointing at
		// the declaration instead of wrapping it a second time.
		// The walk starts with the declaration already seen: a use of the type
		// inside its own option is the declaration, not a deeper path.
		if emitOpt != nil {
			emitOpt(name, "O")
		}
		walkQualType(opt.Elem, []string{"O", "E"}, name, emitOpt, emitConst, map[types2.Type]bool{named: true})
		return
	}
	switch u := u.(type) {
	case *types2.Struct:
		for i := range u.NumFields() {
			f := u.Field(i)
			if f == nil || !f.Exported() {
				continue
			}
			walkQualType(f.Type(), []string{"F" + f.Name()}, name, emitOpt, emitConst, make(map[types2.Type]bool))
		}
	case *types2.Interface:
		for i := range u.NumExplicitMethods() {
			m := u.ExplicitMethod(i)
			if m == nil || !m.Exported() {
				continue
			}
			sig, ok := m.Type().(*types2.Signature)
			if !ok {
				continue
			}
			base := []string{"M" + m.Name()}
			if params := sig.Params(); params != nil {
				for j := range params.Len() {
					v := params.At(j)
					if v == nil {
						continue
					}
					walkQualType(v.Type(), append(slices.Clone(base), fmt.Sprintf("P%d", j)), name, emitOpt, emitConst, make(map[types2.Type]bool))
				}
			}
			if results := sig.Results(); results != nil {
				for j := range results.Len() {
					v := results.At(j)
					if v == nil {
						continue
					}
					walkQualType(v.Type(), append(slices.Clone(base), fmt.Sprintf("R%d", j)), name, emitOpt, emitConst, make(map[types2.Type]bool))
				}
			}
		}
	}
}

// walkAliasQuals records the qualifiers of an exported alias right-hand
// side. The general export drops a top-level option, so the fact carries a
// root marker step ("O") that the overlay applies to the decoded
// right-hand side before any deeper path. Deeper qualifiers reuse the
// ordinary steps under that marker. A right-hand side without a top-level
// option walks with the ordinary empty base.
func walkAliasQuals(name string, rhs types2.Type, emitOpt, emitConst func(string, string)) {
	if opt, ok := unaliasAs[*types2.Option](rhs); ok {
		if emitOpt != nil {
			emitOpt(name, "O")
		}
		walkQualType(opt.Elem, []string{"O", "E"}, name, emitOpt, emitConst, make(map[types2.Type]bool))
		return
	}
	walkQualType(rhs, nil, name, emitOpt, emitConst, make(map[types2.Type]bool))
}

func walkQualType(t types2.Type, path []string, object string, emitOpt, emitConst func(string, string), seen map[types2.Type]bool) {
	switch u := types2.Unalias(t).(type) {
	case *types2.Option:
		if emitOpt != nil {
			emitOpt(object, joinPath(path))
		}
		walkQualType(u.Elem, append(slices.Clone(path), "E"), object, emitOpt, emitConst, seen)
	case *types2.ConstView:
		if emitConst != nil {
			emitConst(object, joinPath(path))
		}
		walkQualType(u.Elem, append(slices.Clone(path), "E"), object, emitOpt, emitConst, seen)
	case *types2.Named:
		// A defined option or constant view reaches its qualifier through
		// this guard too, so a type that holds itself ends here.
		if seen[u] {
			return
		}
		seen[u] = true
		walkQualType(u.Underlying(), path, object, emitOpt, emitConst, seen)
		delete(seen, u)
	default:
		walkQualChildren(u, path, func(t types2.Type, path []string) {
			walkQualType(t, path, object, emitOpt, emitConst, seen)
		})
	}
}

// walkOwnedOpts reports the option paths in t that the enclosing
// declaration spells itself. A defined type keeps its options on its own
// declaration, so the walk stops at its use; an instance of a generic type
// is walked through its instantiated structure, where its type arguments
// sit, unless it is a defined option.
func walkOwnedOpts(t types2.Type, path []string, emit func([]string), seen map[*types2.Named]bool) {
	switch u := types2.Unalias(t).(type) {
	case *types2.Option:
		emit(path)
		walkOwnedOpts(u.Elem, append(slices.Clone(path), "E"), emit, seen)
	case *types2.ConstView:
		walkOwnedOpts(u.Elem, append(slices.Clone(path), "E"), emit, seen)
	case *types2.Named:
		if u.TypeArgs().Len() == 0 || seen[u] {
			return
		}
		under := u.Underlying()
		if _, ok := under.(*types2.Option); ok {
			return
		}
		seen[u] = true
		walkOwnedOpts(under, path, emit, seen)
		delete(seen, u)
	default:
		walkQualChildren(u, path, func(t types2.Type, path []string) {
			walkOwnedOpts(t, path, emit, seen)
		})
	}
}

// walkQualChildren visits each position directly inside t that a
// qualifier path names.
func walkQualChildren(t types2.Type, path []string, visit func(types2.Type, []string)) {
	at := func(t types2.Type, steps ...string) {
		visit(t, append(slices.Clone(path), steps...))
	}
	sig := func(s *types2.Signature, steps ...string) {
		for i := range s.Params().Len() {
			at(s.Params().At(i).Type(), append(steps, fmt.Sprintf("P%d", i))...)
		}
		for i := range s.Results().Len() {
			at(s.Results().At(i).Type(), append(steps, fmt.Sprintf("R%d", i))...)
		}
	}
	if tuple, ok := t.(*types2.LogosTuple); ok {
		t = tuple.Underlying()
	}
	switch u := t.(type) {
	case *types2.Slice:
		at(u.Elem(), "E")
	case *types2.Array:
		at(u.Elem(), "E")
	case *types2.Map:
		at(u.Key(), "K")
		at(u.Elem(), "E")
	case *types2.Pointer:
		at(u.Elem(), "D")
	case *types2.Chan:
		at(u.Elem(), "D")
	case *types2.Signature:
		sig(u)
	case *types2.Struct:
		for i := range u.NumFields() {
			if f := u.Field(i); f.Exported() {
				at(f.Type(), "F"+f.Name())
			}
		}
	case *types2.Interface:
		for i := range u.NumExplicitMethods() {
			m := u.ExplicitMethod(i)
			if s, ok := m.Type().(*types2.Signature); ok && m.Exported() {
				sig(s, "M"+m.Name())
			}
		}
	}
}

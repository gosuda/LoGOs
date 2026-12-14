// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package facts

import (
	"go/token"
	"strconv"
	"strings"

	"cmd/compile/internal/types2"
)

func writeDefaults(pkg *types2.Package, info *types2.Info, f *Facts) {
	if pkg == nil || pkg.Scope() == nil || info == nil || len(info.LogosFieldDefaults) == 0 {
		return
	}
	plan := FactoryNamePlan(info, pkg)
	// A generated factory has no checked declaration for writeOpts to
	// visit. Restore its result with the same option paths as its field.
	for _, opt := range f.Opts {
		head, _, _ := strings.Cut(opt.Path, ".")
		field, ok := strings.CutPrefix(head, "F")
		if !ok {
			continue
		}
		if name := plan[opt.Object+"."+field]; name != "" {
			f.Opts = appendUnique(f.Opts, PathFact{Object: name, Path: "R0" + opt.Path[len(head):]})
		}
	}
	var seen map[DefaultFact]struct{}
	add := func(d DefaultFact) {
		if seen == nil {
			seen = make(map[DefaultFact]struct{}, len(plan))
			for _, prior := range f.Defaults {
				seen[prior] = struct{}{}
			}
		}
		if _, ok := seen[d]; !ok {
			seen[d] = struct{}{}
			f.Defaults = append(f.Defaults, d)
		}
	}
	for _, name := range pkg.Scope().Names() {
		obj, ok := pkg.Scope().Lookup(name).(*types2.TypeName)
		if !ok || obj == nil || !obj.Exported() {
			continue
		}
		named, ok := types2.Unalias(obj.Type()).(*types2.Named)
		if !ok || named.Obj().Pkg() != pkg {
			continue
		}
		st, ok := named.Origin().Underlying().(*types2.Struct)
		if !ok {
			owner := named.Obj().Name()
			WalkDefaultElements(types2.LogosCtNamedRHS(named.Origin()), "", func(path string, elem *types2.Struct) {
				defaults := info.LogosFieldDefaults[elem]
				if len(defaults) == 0 {
					return
				}
				factories := make(map[string]string, len(defaults))
				for _, d := range defaults {
					if d.Owner == "" {
						factory := ElementDefaultName(owner, path, d.Field)
						factories[d.Field] = factory
						add(DefaultFact{Type: owner + "." + path, Field: d.Field, Text: owner + "/" + factory})
					}
				}
				writeElementOpts(f, owner, path, elem, factories)
			})
			continue
		}
		if named.TypeArgs().Len() != 0 {
			continue
		}
		for _, d := range info.LogosFieldDefaults[st] {
			if t := plan[d.Owner+"."+d.Field]; t != "" {
				add(DefaultFact{Type: named.Obj().Name(), Field: d.Field, Text: d.Owner + "/" + t})
			}
		}
	}
}

// writeElementOpts records the options that the collection declaration
// spells in an element, on the collection and on the factories, alias, and
// helper generated for that element. An option inside a field of defined
// type stays on that type's declaration.
func writeElementOpts(f *Facts, owner, path string, elem *types2.Struct, factories map[string]string) {
	var alias string
	for field := range factories {
		if !token.IsExported(field) {
			alias = ElementDefaultName(owner, path, "")
			break
		}
	}
	emit := func(object, at string) {
		f.Opts = appendUnique(f.Opts, PathFact{Object: object, Path: at})
	}
	prefix := strings.Join(strings.Split(path, ""), ".") + "."
	seen := make(map[*types2.Named]bool)
	for i := range elem.NumFields() {
		field := elem.Field(i)
		if field.Name() == "_" {
			continue
		}
		head := "F" + field.Name()
		factory := factories[field.Name()]
		walkOwnedOpts(field.Type(), []string{head}, func(steps []string) {
			at := joinPath(steps)
			emit(owner, prefix+at)
			if factory != "" {
				emit(factory, "R0"+at[len(head):])
			}
			if alias != "" {
				emit(alias, at)
				emit(alias+"_", "P0.D."+at)
				emit(alias+"_", "R0.D."+at)
			}
		}, seen)
	}
}

// WalkDefaultElements visits only the unnamed structs whose literal type
// can be elided under a collection. The object suffix distinguishes the
// two sides of a map even if they have identical Go types.
func WalkDefaultElements(typ types2.Type, path string, visit func(string, *types2.Struct)) {
	switch t := typ.(type) {
	case *types2.Array:
		WalkDefaultElements(t.Elem(), path+"E", visit)
	case *types2.Slice:
		WalkDefaultElements(t.Elem(), path+"E", visit)
	case *types2.Map:
		WalkDefaultElements(t.Key(), path+"K", visit)
		WalkDefaultElements(t.Elem(), path+"E", visit)
	case *types2.Pointer:
		WalkDefaultElements(t.Elem(), path+"D", visit)
	case *types2.Struct:
		visit(path, t)
	}
}

// ElementDefaultName uses the reserved namespace. The length separates
// the container and field even when either name contains underscores.
func ElementDefaultName(owner, path, field string) string {
	return "Logos_Default_" + path + "_" + strconv.Itoa(len(owner)) + "_" + owner + "_" + field
}

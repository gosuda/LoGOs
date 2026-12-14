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
		if !ok || named.Obj().Pkg() != pkg || named.TypeArgs().Len() != 0 {
			continue
		}
		st, ok := named.Underlying().(*types2.Struct)
		if !ok {
			WalkDefaultElements(types2.LogosCtNamedRHS(named), "", func(path string, elem *types2.Struct) {
				for _, d := range info.LogosFieldDefaults[elem] {
					if d.Owner == "" && token.IsExported(d.Field) {
						name := named.Obj().Name()
						add(DefaultFact{Type: name + "." + path, Field: d.Field, Text: name + "/" + ElementDefaultName(name, path, d.Field)})
					}
				}
			})
			continue
		}
		for _, d := range info.LogosFieldDefaults[st] {
			if t := plan[d.Owner+"."+d.Field]; t != "" {
				add(DefaultFact{Type: named.Obj().Name(), Field: d.Field, Text: d.Owner + "/" + t})
			}
		}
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

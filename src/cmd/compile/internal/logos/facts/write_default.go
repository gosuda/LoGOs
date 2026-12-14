// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package facts

import (
	"cmd/compile/internal/types2"
)

func writeDefaults(pkg *types2.Package, info *types2.Info, f *Facts) {
	if pkg == nil || pkg.Scope() == nil || info == nil || len(info.LogosFieldDefaults) == 0 {
		return
	}
	plan := FactoryNamePlan(info, pkg)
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
			continue
		}
		for _, d := range info.LogosFieldDefaults[st] {
			if t := plan[d.Owner+"."+d.Field]; t != "" {
				add(DefaultFact{Type: named.Obj().Name(), Field: d.Field, Text: d.Owner + "/" + t})
			}
		}
	}
}

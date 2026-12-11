// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"internal/logosfile"
	"maps"
	"slices"

	"cmd/compile/internal/types2"
)

const unionCaseExportPrefix = "Logos_UnionCase_"

func exportedUnionCaseAlias(obj *types2.TypeName) string {
	pkg := obj.Pkg()
	if pkg == nil || obj.Exported() || obj.Parent() != pkg.Scope() {
		return ""
	}
	file := obj.Pos().FileBase()
	if file == nil || !logosfile.Is(file.Filename()) {
		return ""
	}
	name := unionCaseExportPrefix + obj.Name()
	if alias, ok := pkg.Scope().Lookup(name).(*types2.TypeName); ok && alias.IsAlias() {
		return name
	}
	return ""
}

func (fl *fileLower) exportUnionCaseNames() {
	if !logosfile.Is(fl.base.Filename()) {
		return
	}
	pkg := fl.pkg.tpkg
	var hidden map[string]*types2.TypeName
	for _, name := range pkg.Scope().Names() {
		obj, ok := pkg.Scope().Lookup(name).(*types2.TypeName)
		if !ok || !obj.Exported() {
			continue
		}
		members, ok := types2.LogosUnionTerms(obj.Type())
		if !ok {
			continue
		}
		for _, t := range members {
			typeNamesAllow(t, func(member *types2.TypeName) bool {
				if !member.Exported() && member.Pkg() == pkg && member.Parent() == pkg.Scope() && member.Pos().FileBase() == fl.base {
					if hidden == nil {
						hidden = make(map[string]*types2.TypeName)
					}
					hidden[member.Name()] = member
				}
				return true
			})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(hidden)) {
		obj := hidden[name]
		decl, text := caseTypeAliasDecl(obj, unionCaseExportPrefix+name, obj.Pos(), fl.caseTypeQualifier)
		fl.file.DeclList = append(fl.file.DeclList, decl)
		fl.add(fl.orig, fl.orig, "\n"+text+"\n")
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	. "internal/types/errors"
)

// logosMarkPendingNamed records a local alias or defined type whose
// right-hand side is still pending at declaration, so introspection
// over it waits for instantiation. A right-hand side that is itself
// pending, such as comptime.Elem[T], marks the name in logosElemAlias:
// predicates and layout calls over it defer. A right-hand side whose
// storage holds a pending form, such as [1]comptime.Elem[T] or
// struct{ X comptime.Elem[T] }, records the name in logosPendingArray
// with its count of known array dimensions around the form, 0 when no
// array shape wraps it: layout calls over the name defer, while IsArray
// and Len still fold the known shape. Names with their own type
// parameters stay unmarked and concrete names keep resolving eagerly.
func (check *Checker) logosMarkPendingNamed(obj *TypeName, tdecl *syntax.TypeDecl, generic bool) {
	if generic {
		return
	}
	if check.logosComptimeTypePending(tdecl.Type) {
		if check.logosElemAlias == nil {
			check.logosElemAlias = make(map[*TypeName]bool)
		}
		check.logosElemAlias[obj] = true
	}
	if check.logosComptimeLayoutPending(tdecl.Type) {
		if check.logosPendingArray == nil {
			check.logosPendingArray = make(map[*TypeName]int)
		}
		check.logosPendingArray[obj] = check.logosComptimePendingDims(tdecl.Type)
	}
}

func (check *Checker) logosDeclScheduleVarExports(obj *Var, lhs []*Var) {
	if obj.Parent() == check.pkg.scope {
		check.later(func() {
			if obj.Exported() {
				check.logosDeclReadonlyExport(obj)
			}
			for _, v := range lhs {
				if v != obj && v.Exported() {
					check.logosDeclReadonlyExport(v)
				}
			}
		}).describef(obj, "readonly variable exports")
	}
}

func (check *Checker) logosDeclScheduleTypeExport(obj *TypeName) {
	if obj.Exported() && obj.Parent() == check.pkg.scope {
		check.later(func() {
			check.logosDeclReadonlyExport(obj)
		}).describef(obj, "readonly export %s", obj.name)
	}
}

func (check *Checker) logosDeclScheduleFuncExport(obj *Func) {
	if obj.Exported() {
		check.later(func() {
			check.logosDeclReadonlyExport(obj)
		}).describef(obj, "readonly export %s", obj.name)
	}
}

func (check *Checker) logosDeclReadonlyExport(obj Object) {
	if logosContainsReadonlyDescendants(obj.Type()) {
		check.errorf(obj, BadDecl, "cannot export %s with readonly descendants before qualification export encoding is supported", obj.Name())
	}
}

// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import "bytes"

func LogosTypeStringWithNames(typ Type, qf Qualifier, names func(*TypeName) string) string {
	var buf bytes.Buffer
	w := newTypeWriter(&buf, qf)
	w.logosNames = names
	w.logosLocal = true
	w.typ(typ)
	return buf.String()
}

// LogosEjectTypeString visits the objects named by the printed type.
// It spells function-local types without a package qualifier.
func LogosEjectTypeString(typ Type, qf Qualifier, visit func(Object)) string {
	var buf bytes.Buffer
	w := newTypeWriter(&buf, qf)
	w.logosLocal = true
	w.logosName = visit
	w.typ(typ)
	return buf.String()
}

// logosTypeName writes the LoGOs spelling of obj, when it has one, and
// reports whether it did.
func (w *typeWriter) logosTypeName(obj *TypeName) bool {
	if w.logosLocal && obj.pkg != nil && obj.parent != nil && obj.parent != obj.pkg.scope {
		w.string(obj.name)
		return true
	}
	if w.logosName != nil {
		w.logosName(obj)
	}
	return w.logosCgoTypeName(obj)
}

func (w *typeWriter) logosRenamedType(obj *TypeName) bool {
	if w.logosNames == nil {
		return false
	}
	if name := w.logosNames(obj); name != "" {
		w.string(name)
		return true
	}
	return false
}

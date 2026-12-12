// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types_test

import (
	"bytes"
	"fmt"
	"slices"
)

// goTypesSource handles differences that are not isolated hook calls, such as
// narrowing state split across statements. Match complete lines exactly once
// so a changed compiler operation cannot disappear from the comparison.
func goTypesSource(filename string, src []byte) []byte {
	replace := func(old, new string) {
		match := []byte("\n" + old + "\n")
		i := bytes.Index(src, match)
		if i < 0 || bytes.Contains(src[i+len(match)-1:], match) {
			panic(fmt.Sprintf("go/types generation: expected exactly one %q in %s", old, filename))
		}
		if new != "" {
			new += "\n"
		}
		src = slices.Replace(src, i+1, i+len(match), []byte(new)...)
	}

	switch filename {
	case "assignments.go":
		replace(`	copiedNonNil := false
	if lhs.typ == nil {
		copiedNonNil = check.logosUnnarrowOperand(x)`, `	if lhs.typ == nil {`)
		replace(`	if copiedNonNil && x.isValid() {
		check.logosPushNarrow([]*Var{lhs})
	}`, "")
	case "builtins.go":
		return goTypesPanicSource(src)
	case "literals.go":
		replace(`			facts := check.logosSnapshot()
			check.later(func() {
				saved := check.logosNarrow
				check.logosNarrow = facts`, `			check.later(func() {`)
		replace(`				check.logosNarrow = saved`, "")
	case "typestring.go":
		// stripLogosFields removes the trailing compiler fields and their
		// positional initializers together, checking the original arity.
		replace(`	return &typeWriter{buf: buf, seen: make(map[Type]bool), qf: qf, paramNames: true}`,
			`	return &typeWriter{buf, make(map[Type]bool), qf, nil, nil, true, false, false, nil, false, nil}`)
		replace(`	return &typeWriter{buf: buf, seen: make(map[Type]bool), ctxt: ctxt}`,
			`	return &typeWriter{buf, make(map[Type]bool), nil, ctxt, nil, false, false, false, nil, false, nil}`)
		replace(`		w.typeName(t.Obj())
		if t.inst != nil {`, `		w.typeName(t.obj) // when hashing written for readability of the hash only
		if t.inst != nil {`)
		replace(`	case *Alias:
		w.typeName(t.Obj())`, `	case *Alias:
		w.typeName(t.obj)`)
	}
	return src
}

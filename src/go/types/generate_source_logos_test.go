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
	}
	return src
}

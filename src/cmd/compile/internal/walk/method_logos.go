// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package walk

import (
	"go/constant"

	"cmd/compile/internal/ir"
)

// staticMethodName looks up arg in the pre-walk staticMethodNames map.
func staticMethodName(arg ir.Node) (string, bool) {
	if arg == nil || staticMethodNames == nil {
		return "", false
	}
	name, ok := staticMethodNames[arg]
	return name, ok
}

// staticMethodNamePreWalk runs only in analyzePreWalk, before walk mutates fn.
func staticMethodNamePreWalk(arg ir.Node, ro *ir.ReassignOracle) (string, bool) {
	for n := arg; n != nil; {
		if ir.IsConst(n, constant.String) {
			if n == arg || ro.StaticValue(arg) == n {
				return constant.StringVal(n.Val()), true
			}
			break
		}
		name, ok := n.(*ir.Name)
		if !ok || name.Class != ir.PAUTO || name.Curfn != ir.CurFunc {
			break
		}
		if name.IsClosureVar() || name.Byval() || name.Addrtaken() {
			break
		}
		def, ok := name.Defn.(*ir.AssignStmt)
		if !ok || def.Op() != ir.OAS || !def.Def || def.X != name {
			break
		}
		n = def.Y
	}
	return "", false
}

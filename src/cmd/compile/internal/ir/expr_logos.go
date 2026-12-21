// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ir

import (
	"bytes"
	"fmt"

	"cmd/compile/internal/types"
)

// PromotedMethodSym returns the entry point for an unbound method and reports
// whether its wrapper can be shared. CalcMethods records a fixed adjustment
// only for promoted pointer methods reached through embedded values.
func PromotedMethodSym(recv *types.Type, method *types.Field) (*types.Sym, bool) {
	if method.Embedded != 1 || !recv.IsPtr() || types.IsInterfaceMethod(method.Type) ||
		method.Offset == types.BADWIDTH || method.Nname == nil {
		return MethodSym(recv, method.Sym), false
	}

	derefs := 0
	for t := recv; t.IsPtr(); t = t.Elem() {
		derefs++
	}
	recvMode := ""
	if recv.Elem().NotInHeap() {
		recvMode = "n"
	}

	target := method.Nname.Sym()
	var b bytes.Buffer
	fmt.Fprintf(&b, ".embed.%d%s.%d.", derefs, recvMode, method.Offset)
	b.WriteString(target.Pkg.Prefix)
	b.WriteByte('.')
	b.WriteString(target.Name)
	sym := target.Pkg.LookupBytes(b.Bytes())
	sym.SetFunc(true)
	return sym, true
}

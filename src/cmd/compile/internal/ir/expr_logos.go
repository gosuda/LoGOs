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
// Sharing puts the wrapper in the target method's package and the link-time
// capability audit attributes a wrapper by its symbol's package, so a wrapper
// shares only when the receiver type's base package is the target method's
// package; a wrapper forwarding into another package keeps its own symbol.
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
	base := recv
	for base.IsPtr() {
		base = base.Elem()
	}
	if base.Sym() == nil {
		return MethodSym(recv, method.Sym), false
	}
	if base.Sym().Pkg == nil || target.Pkg == nil || base.Sym().Pkg.Path != target.Pkg.Path {
		return MethodSym(recv, method.Sym), false
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, ".embed.%d%s.%d.", derefs, recvMode, method.Offset)
	b.WriteString(target.Pkg.Prefix)
	b.WriteByte('.')
	b.WriteString(target.Name)
	sym := target.Pkg.LookupBytes(b.Bytes())
	sym.SetFunc(true)
	return sym, true
}

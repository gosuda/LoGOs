// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package noder

import (
	"strings"

	"cmd/compile/internal/base"
	"cmd/compile/internal/ir"
	"cmd/compile/internal/logos"
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/typecheck"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/bindir"
	"cmd/internal/src"
)

var pendingBindSchema *bindir.Schema

func logosBindBegin(pkg *types2.Package, files []*syntax.File, isLogos bool) {
	if base.LogosMode != "bind" || pendingBindSchema != nil {
		return
	}
	if base.LogosBindOut == "" {
		base.ErrorfAt(src.NoXPos, 0, "logos: -logos.mode=bind needs -logos.bindout=FILE")
		base.ErrorExit()
	}
	base.ExitIfErrors()
	sources, _ := nextInputs(files)
	dirs := logos.ScanBindDirectives(files, sources)
	pendingBindSchema = logos.ExtractBindSchemaWithDirectives(pkg, isLogos, dirs)
}

func LogosBindWrite() {
	if pendingBindSchema == nil {
		return
	}
	base.ExitIfErrors()
	logos.ApplyBindEscapeFacts(pendingBindSchema, collectBindNoEscapeParams())
	if err := logos.WriteBindSchema(pendingBindSchema, base.LogosBindOut); err != nil {
		base.ErrorfAt(src.NoXPos, 0, "logos: %v", err)
		base.ErrorExit()
	}
}

func collectBindNoEscapeParams() map[string][]bool {
	if typecheck.Target == nil {
		return nil
	}
	funcHasCtx := make(map[string]bool)
	for _, fn := range pendingBindSchema.Functions {
		funcHasCtx[fn.Name] = fn.HasContext
	}
	for _, h := range pendingBindSchema.Handles {
		for _, m := range h.Methods {
			funcHasCtx[h.Name+"."+m.Name] = m.HasContext
		}
	}

	out := make(map[string][]bool)
	for _, fn := range typecheck.Target.Funcs {
		if fn == nil || fn.OClosure != nil || fn.Sym() == nil || fn.Type() == nil {
			continue
		}
		key := bindIRFuncKey(fn)
		if key == "" {
			continue
		}
		params := fn.Type().Params()
		start := 0
		if funcHasCtx[key] && len(params) > 0 {
			start = 1
		}
		mask := make([]bool, 0, max(0, len(params)-start))
		for i := start; i < len(params); i++ {
			name, ok := params[i].Nname.(*ir.Name)
			mask = append(mask, ok && name != nil && name.Esc() == ir.EscNone)
		}
		out[key] = mask
	}
	return out
}

func bindIRFuncKey(fn *ir.Func) string {
	rec := fn.Type().Recv()
	rawName := fn.Sym().Name
	if rec == nil {
		if strings.Contains(rawName, ".") {
			return ""
		}
		return rawName
	}
	t := rec.Type
	if t == nil {
		return ""
	}
	if t.IsPtr() {
		t = t.Elem()
	}
	if t == nil || t.Sym() == nil {
		return ""
	}
	methodName := rawName
	if idx := strings.LastIndex(rawName, "."); idx >= 0 {
		methodName = rawName[idx+1:]
	}
	return t.Sym().Name + "." + methodName
}

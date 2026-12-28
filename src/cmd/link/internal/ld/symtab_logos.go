// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"flag"
	"strings"

	"cmd/link/internal/loader"
	"cmd/link/internal/sym"
)

var flagLogosSymstrip = flag.Bool("logos.symstrip", false, "prune compiler-synthetic non-text metadata symbols from OS symbol tables")

// logosShouldPruneSymtabName reports whether a non-text reachable symbol name
// is a compiler- or linker-generated internal auxiliary record rather than a
// user/package global or runtime section marker.
func logosShouldPruneSymtabName(name string) bool {
	if name == "" || name[0] == '.' {
		return false
	}
	if strings.HasPrefix(name, "runtime.") || strings.HasPrefix(name, "go:build") {
		return false
	}
	if isStaticTmp(name) {
		return true
	}
	if strings.HasPrefix(name, "$f32.") || strings.HasPrefix(name, "$f64.") ||
		strings.HasPrefix(name, "gclocals·") || strings.HasPrefix(name, "gcargs·") ||
		strings.HasPrefix(name, "gclocals.") || strings.HasPrefix(name, "gcargs.") {
		return true
	}
	for _, suf := range []string{
		".arginfo0",
		".arginfo1",
		".argliveinfo",
		".wrapnil",
		".stkobj",
		".opendefer",
		"..inittask",
	} {
		if strings.HasSuffix(name, suf) {
			return true
		}
	}
	return strings.Contains(name, ".dict.") || strings.Contains(name, ".map.init.")
}

func (ctxt *Link) logosPruneSyntheticSymtab() {
	if !*flagLogosSymstrip || *FlagS {
		return
	}
	if ctxt.IsExternal() || ctxt.DynlinkingGo() || ctxt.BuildMode == BuildModePlugin || ctxt.CanUsePlugins() {
		return
	}
	ldr := ctxt.loader
	nsym := loader.Sym(ldr.NSym())
	for s := loader.Sym(1); s < nsym; s++ {
		if !ldr.AttrReachable(s) || ldr.AttrSpecial(s) || ldr.AttrNotInSymbolTable(s) {
			continue
		}
		if ldr.AttrCgoExport(s) {
			continue
		}
		st := ldr.SymType(s)
		if st.IsText() || st == sym.SHOSTOBJ || st == sym.SDYNIMPORT || st == sym.SUNDEFEXT || st == sym.STLSBSS {
			continue
		}
		if logosShouldPruneSymtabName(ldr.SymName(s)) {
			ldr.SetAttrNotInSymbolTable(s, true)
		}
	}
}

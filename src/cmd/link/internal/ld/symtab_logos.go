// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package ld

import (
	"cmd/internal/objabi"
	"flag"
	"strings"

	"cmd/link/internal/loader"
	"cmd/link/internal/sym"
)

var flagLogosSymstrip = flag.Bool("logos.symstrip", false, "prune compiler-synthetic non-text metadata symbols from OS symbol tables")

func logosIsFIPSSymName(name string) bool {
	if !strings.HasPrefix(name, "go:") {
		return false
	}
	switch name {
	case "go:fipsinfo",
		"go:textfipsstart", "go:textfipsend",
		"go:rodatafipsstart", "go:rodatafipsend",
		"go:noptrdatafipsend", "go:noptrdatafipsstart",
		"go:datafipsstart", "go:datafipsend":
		return true
	}
	return strings.HasPrefix(name, "go:fips")
}

func logosIsPreservedSymName(name string) bool {
	if name == "" || name[0] == '.' {
		return true
	}
	if name == "runtime..inittask" || (strings.HasPrefix(name, "runtime.") && !strings.HasPrefix(name, "runtime..")) {
		return true
	}
	return strings.HasPrefix(name, "go:build") ||
		logosIsFIPSSymName(name) ||
		strings.HasPrefix(name, "go:link.") ||
		strings.HasPrefix(name, "go:plugin.")
}

// logosShouldPruneSyntheticDataSym reports whether a non-text symbol is a
// compiler- or linker-generated metadata record identified by non-identifier
// symbol syntax (such as "type:*", "go:itab.*", "go:func.*"/"go:funcdesc",
// "go:string.*", "go:map.*", "*·f", "..stmp_", "..inittask", "..dict",
// "..typeAssert.", "..interfaceSwitch.", "..gobytes.", content-hashed
// "$f32."/"$f64."/"$i32."/"$i64."/"$i128." literal pools, or content-hashed
// "gclocals·"/"gcargs·" bitmaps) rather than a user-declared package global or
// runtime/buildinfo/FIPS marker.
//
// Compiler-emitted descriptors using reserved `:`/`·`/`..` syntax (such as
// `..stmp_*`, `..dict*`, `..typeAssert.*`, and `..interfaceSwitch.*`) often
// carry an Aux GoType for linker GC-mask generation, which is unaffected by
// AttrNotInSymbolTable; those are pruned regardless of hasGoType.
//
// Per-function metadata symbols whose names use ordinary single-dot suffixes
// (such as ".arginfo0", ".wrapnil", ".stkobj", or ".opendefer") are never
// matched by name alone, because user globals like `var arginfo0 = 1` produce
// `pkg.arginfo0`; those are pruned exclusively via object-file Aux provenance
// on ctxt.Textp functions in logosCollectFuncMetadataAuxSyms.
func logosShouldPruneSyntheticDataSym(name string, st sym.SymKind, contentHashed, hasGoType bool) bool {
	if st.IsText() || logosIsPreservedSymName(name) {
		return false
	}
	if strings.HasPrefix(name, "type:") ||
		strings.HasPrefix(name, "go:itab.") ||
		name == "go:func.*" ||
		name == "go:funcdesc" ||
		strings.HasPrefix(name, "go:func.") ||
		strings.HasPrefix(name, "go:string.") ||
		strings.HasPrefix(name, "go:map.") ||
		name == "go:main.inittasks" ||
		name == "go:runtime.inittasks" ||
		strings.HasSuffix(name, "·f") {
		return true
	}
	if isStaticTmp(name) ||
		strings.HasSuffix(name, "..inittask") ||
		strings.Contains(name, "..dict") ||
		strings.Contains(name, "..typeAssert.") ||
		strings.Contains(name, "..interfaceSwitch.") ||
		strings.Contains(name, "..gobytes.") {
		return true
	}
	if hasGoType || st != sym.SRODATA {
		return false
	}
	if contentHashed && (strings.HasPrefix(name, "$f32.") ||
		strings.HasPrefix(name, "$f64.") ||
		strings.HasPrefix(name, "$i32.") ||
		strings.HasPrefix(name, "$i64.") ||
		strings.HasPrefix(name, "$i128.")) {
		return true
	}
	if contentHashed && (strings.HasPrefix(name, "gclocals·") || strings.HasPrefix(name, "gcargs·")) {
		return true
	}
	return false
}

// logosCollectFuncMetadataAuxSyms gathers auxiliary FUNCDATA, PCDATA, and SEH
// unwind symbols attached directly to reachable text functions via goobj.Aux
// records in the object loader.
func (ctxt *Link) logosCollectFuncMetadataAuxSyms() map[loader.Sym]struct{} {
	ldr := ctxt.loader
	auxSet := make(map[loader.Sym]struct{}, len(ctxt.Textp)*2)
	var scratch []loader.Sym
	add := func(s loader.Sym) {
		if s != 0 {
			auxSet[s] = struct{}{}
		}
	}
	for _, fn := range ctxt.Textp {
		if !ldr.SymType(fn).IsText() {
			continue
		}
		for _, fd := range ldr.Funcdata(fn, scratch) {
			add(fd)
		}
		pcsp, pcfile, pcline, pcinline, pcdata := ldr.PcdataAuxs(fn, scratch)
		add(pcsp)
		add(pcfile)
		add(pcline)
		add(pcinline)
		for _, pd := range pcdata {
			add(pd)
		}
		add(ldr.SEHUnwindSym(fn))
	}
	return auxSet
}

type logosExtRelocHazards struct {
	anyTarget    loader.Bitmap
	directTarget loader.Bitmap
}

// logosCollectExtRelocHazards scans reachable symbols in external linking mode
// to identify (1) symbols targeted by at least one relocation and (2) symbols
// targeted by relocations that bypass FoldSubSymbolOffset (such as raw
// host-object relocations, TLS relocations, or DWARF relocations).
func (ctxt *Link) logosCollectExtRelocHazards(nsym loader.Sym) logosExtRelocHazards {
	ldr := ctxt.loader
	haz := logosExtRelocHazards{
		anyTarget:    loader.MakeBitmap(int(nsym) + 1),
		directTarget: loader.MakeBitmap(int(nsym) + 1),
	}
	for src := loader.Sym(1); src < nsym; src++ {
		if !ldr.AttrReachable(src) {
			continue
		}
		srcIsDWARF := ldr.SymType(src).IsDWARF()
		srcIsHost := ldr.SymType(src) == sym.SHOSTOBJ || ldr.SubSym(src) != 0 || ldr.AttrSubSymbol(src)
		relocs := ldr.Relocs(src)
		nrel := relocs.Count()
		for ri := 0; ri < nrel; ri++ {
			r := relocs.At(ri)
			if r.Siz() == 0 && r.Type() != objabi.R_XCOFFREF {
				continue
			}
			rs := r.Sym()
			if rs == 0 || rs >= nsym {
				continue
			}
			haz.anyTarget.Set(rs)
			rt := r.Type()
			if srcIsDWARF || srcIsHost ||
				rt >= objabi.ElfRelocOffset ||
				rt == objabi.R_TLS_LE ||
				rt == objabi.R_TLS_IE ||
				rt == objabi.R_XCOFFREF ||
				rt == objabi.R_DWARFSECREF {
				haz.directTarget.Set(rs)
			}
		}
	}
	return haz
}

type logosExtCarriers struct {
	ctxt      *Link
	rodata    loader.Sym
	rorelro   loader.Sym
	noptrdata loader.Sym
	data      loader.Sym
	bss       loader.Sym
	noptrbss  loader.Sym
	allowRW   bool
}

func newLogosExtCarriers(ctxt *Link) logosExtCarriers {
	ldr := ctxt.loader
	// Darwin and Windows ARM64 external relocations use narrow 24-bit/21-bit
	// addends and rely on gensymlate offset labels derived from CarrierSymByType
	// sizes, which dodata tracks for read-only/RELRO sections. Keep writable
	// section folding disabled on those two targets so large writable sections
	// never exceed narrow addend limits.
	allowRW := !((ctxt.IsDarwin() || ctxt.IsWindows()) && ctxt.IsARM64())
	validBoundary := func(name string) loader.Sym {
		if !allowRW {
			return 0
		}
		s := ldr.Lookup(name, 0)
		if s == 0 || ldr.AttrNotInSymbolTable(s) || len(ldr.Data(s)) != 0 || ldr.OuterSym(s) != 0 {
			return 0
		}
		return s
	}
	return logosExtCarriers{
		ctxt:      ctxt,
		rodata:    CarrierSymByType[sym.SRODATA].Sym,
		rorelro:   CarrierSymByType[sym.SRODATARELRO].Sym,
		noptrdata: validBoundary("runtime.noptrdata"),
		data:      validBoundary("runtime.data"),
		bss:       validBoundary("runtime.bss"),
		noptrbss:  validBoundary("runtime.noptrbss"),
		allowRW:   allowRW,
	}
}

func (ec *logosExtCarriers) ensureGroupCarrier(slot *loader.Sym, name string, kind sym.SymKind) loader.Sym {
	if *slot != 0 {
		return *slot
	}
	ldr := ec.ctxt.loader
	sb := ldr.CreateSymForUpdate(name, 0)
	sb.SetType(kind)
	sb.SetSize(0)
	sb.SetAlign(int32(ec.ctxt.Arch.PtrSize))
	sb.SetLocal(true)
	c := sb.Sym()
	if CarrierSymByType[kind].Sym == 0 {
		setCarrierSym(kind, c)
	} else {
		CarrierSymByType[kind].Sym = c
	}
	*slot = c
	return c
}

func (ec *logosExtCarriers) carrierFor(s loader.Sym, st sym.SymKind) loader.Sym {
	ldr := ec.ctxt.loader
	switch st {
	case sym.SRODATA:
		relocs := ldr.Relocs(s)
		if ec.ctxt.UseRelro() && relocs.Count() > 0 {
			return ec.ensureGroupCarrier(&ec.rorelro, "go:rodata.relro.*", sym.SRODATARELRO)
		}
		return ec.ensureGroupCarrier(&ec.rodata, "go:rodata.*", sym.SRODATA)
	case sym.SRODATARELRO:
		return ec.ensureGroupCarrier(&ec.rorelro, "go:rodata.relro.*", sym.SRODATARELRO)
	case sym.STYPE, sym.SGOFUNC, sym.SGOSTRING, sym.SGCBITS, sym.SGCMASK:
		c := CarrierSymByType[st].Sym
		if c != 0 && !ldr.AttrNotInSymbolTable(c) {
			return c
		}
		return 0
	case sym.SNOPTRDATA:
		return ec.noptrdata
	case sym.SDATA:
		return ec.data
	case sym.SBSS:
		return ec.bss
	case sym.SNOPTRBSS:
		return ec.noptrbss
	default:
		return 0
	}
}

func logosIsActiveCarrierSym(s loader.Sym) bool {
	if s == 0 {
		return false
	}
	for i := range CarrierSymByType {
		if CarrierSymByType[i].Sym == s {
			return true
		}
	}
	return false
}

func (ctxt *Link) logosPruneSyntheticSymtab() {
	if !*flagLogosSymstrip || *FlagS {
		return
	}
	if ctxt.DynlinkingGo() || ctxt.BuildMode == BuildModePlugin || ctxt.CanUsePlugins() || ctxt.IsAIX() || ctxt.IsWasm() {
		return
	}
	isExt := ctxt.IsExternal()
	if isExt && ctxt.BuildMode != BuildModeExe && ctxt.BuildMode != BuildModePIE {
		return
	}

	ldr := ctxt.loader
	funcAux := ctxt.logosCollectFuncMetadataAuxSyms()
	nsym := loader.Sym(ldr.NSym())

	var hazards logosExtRelocHazards
	var extCarriers logosExtCarriers
	if isExt {
		hazards = ctxt.logosCollectExtRelocHazards(nsym)
		extCarriers = newLogosExtCarriers(ctxt)
	}

	for s := loader.Sym(1); s < nsym; s++ {
		if !ldr.AttrReachable(s) || ldr.AttrSpecial(s) || ldr.AttrNotInSymbolTable(s) {
			continue
		}
		if ldr.AttrCgoExport(s) || ldr.AttrSubSymbol(s) || ldr.SubSym(s) != 0 {
			continue
		}
		outer := ldr.OuterSym(s)
		if outer != 0 && ldr.SubSym(outer) != 0 {
			// Host-object interior symbol attached via AddInteriorSym.
			continue
		}
		st := ldr.SymType(s)
		if st.IsText() || st.IsDWARF() || st == sym.SHOSTOBJ || st == sym.SDYNIMPORT || st == sym.SUNDEFEXT || st == sym.STLSBSS || st == sym.SXREF {
			continue
		}
		name := ldr.SymName(s)
		if logosIsPreservedSymName(name) {
			continue
		}
		hasGoType := ldr.SymGoType(s) != 0
		_, isAux := funcAux[s]
		isCompilerLocal := isExt && ldr.IsFileLocal(s) && !ldr.IsFromAssembly(s) && ldr.SymPkg(s) != ""
		if !(isAux && !hasGoType) && !(isCompilerLocal && !hasGoType) && !logosShouldPruneSyntheticDataSym(name, st, ldr.LogosIsContentAddressable(s), hasGoType) {
			continue
		}

		if !isExt {
			ldr.SetAttrNotInSymbolTable(s, true)
			continue
		}

		// External linking: keep active carrier symbols and any symbol targeted by
		// non-folding relocations; fold other relocated synthetic symbols into a
		// section-matched carrier so FoldSubSymbolOffset emits valid relocations.
		if logosIsActiveCarrierSym(s) || hazards.directTarget.Has(s) {
			continue
		}
		if outer != 0 {
			if !ldr.AttrNotInSymbolTable(outer) {
				ldr.SetAttrNotInSymbolTable(s, true)
			}
			continue
		}
		if !hazards.anyTarget.Has(s) {
			ldr.SetAttrNotInSymbolTable(s, true)
			continue
		}
		if ldr.SymSize(s) <= 0 || ldr.SymSect(s) != nil {
			continue
		}
		if c := extCarriers.carrierFor(s, st); c != 0 && c != s {
			ldr.SetCarrierSym(s, c)
			ldr.SetAttrNotInSymbolTable(s, true)
		}
	}
}

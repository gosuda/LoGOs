// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"strings"
)

type cArtifacts struct {
	HeaderName string
	SourceName string
	PkgCfgName string
	Header     []byte
	Source     []byte
	PkgConfig  []byte
}

type cGen struct {
	s            *nativeSchema
	p            string
	upperP       string
	typeNames    map[string]string
	codecIDs     map[string]int
	fwdDecls     strings.Builder
	typeDefs     strings.Builder
	freeProtos   strings.Builder
	freeDefs     strings.Builder
	codecProt    strings.Builder
	codecDefs    strings.Builder
	extProtos    strings.Builder
	apiProtos    strings.Builder
	apiDefs      strings.Builder
	emittedDef   map[string]bool
	emittingDef  map[string]bool
	emittedMap   map[string]bool
	deferredDefs []*bindType
	opNames      map[*bindFunc]string
	unionTags    map[string][]string
}

var cReservedWords = map[string]bool{
	"alignas": true, "alignof": true, "and": true, "and_eq": true, "asm": true,
	"atomic_cancel": true, "atomic_commit": true, "atomic_noexcept": true, "auto": true,
	"bitand": true, "bitor": true, "bool": true, "break": true, "case": true,
	"catch": true, "char": true, "char8_t": true, "char16_t": true, "char32_t": true,
	"class": true, "compl": true, "concept": true, "const": true, "consteval": true,
	"constexpr": true, "constinit": true, "const_cast": true, "continue": true,
	"co_await": true, "co_return": true, "co_yield": true, "decltype": true,
	"default": true, "delete": true, "do": true, "double": true, "dynamic_cast": true,
	"else": true, "enum": true, "errno": true, "explicit": true, "export": true,
	"extern": true, "false": true, "float": true, "for": true, "friend": true,
	"goto": true, "if": true, "inline": true, "int": true, "long": true,
	"mutable": true, "namespace": true, "new": true, "noexcept": true, "not": true,
	"not_eq": true, "nullptr": true, "operator": true, "or": true, "or_eq": true,
	"private": true, "protected": true, "public": true, "reflexpr": true,
	"register": true, "reinterpret_cast": true, "requires": true, "restrict": true,
	"return": true, "short": true, "signed": true, "sizeof": true, "static": true,
	"static_assert": true, "static_cast": true, "struct": true, "switch": true,
	"synchronized": true, "template": true, "this": true, "thread_local": true,
	"throw": true, "true": true, "try": true, "typedef": true, "typeid": true,
	"typename": true, "union": true, "unsigned": true, "using": true, "virtual": true,
	"void": true, "volatile": true, "wchar_t": true, "while": true, "xor": true,
	"xor_eq": true,
}

func cFieldIdent(name string) string {
	id := snakeIdent(name)
	if cReservedWords[id] {
		return id + "_"
	}
	return id
}

func uniqueCIdents(names []string) []string {
	used := map[string]int{}
	out := make([]string, len(names))
	for i, raw := range names {
		id := cFieldIdent(raw)
		used[id]++
		if used[id] > 1 {
			id = fmt.Sprintf("%s_%d", id, used[id])
		}
		out[i] = id
	}
	return out
}

func (cg *cGen) unionEnumNames(t *bindType) []string {
	if cg.unionTags == nil {
		cg.unionTags = map[string][]string{}
	}
	if names, ok := cg.unionTags[t.Key]; ok {
		return names
	}
	upper := strings.ToUpper(strings.TrimSuffix(cg.cTypeName(t), "_t"))
	used := map[string]bool{upper + "_NONE": true}
	names := make([]string, len(t.Union.Variants))
	for i, v := range t.Union.Variants {
		base := upper + "_" + strings.ToUpper(sanitizeCIdent(v.Name))
		name := base
		for suf := 2; used[name]; suf++ {
			name = fmt.Sprintf("%s_%d", base, suf)
		}
		used[name] = true
		names[i] = name
	}
	cg.unionTags[t.Key] = names
	return names
}

func generateCBindings(s *nativeSchema) *cArtifacts {
	cg := &cGen{
		s:           s,
		p:           s.CPrefix,
		upperP:      strings.ToUpper(s.CPrefix),
		typeNames:   map[string]string{},
		codecIDs:    map[string]int{},
		emittedDef:  map[string]bool{},
		emittingDef: map[string]bool{},
		emittedMap:  map[string]bool{},
		opNames:     cSymbolMap(s),
		unionTags:   map[string][]string{},
	}

	// Register named structs, unions, and handles upfront.
	for _, hd := range s.Handles {
		hType := fmt.Sprintf("%s_%s_t", cg.p, sanitizeCIdent(hd.Name))
		fmt.Fprintf(&cg.typeDefs, "typedef struct { uint64_t id; } %s;\n", hType)
		fmt.Fprintf(&cg.apiProtos, "int32_t %s_%s_release(%s *h, %s_error_t *err);\n", cg.p, sanitizeCIdent(hd.Name), hType, cg.p)
		fmt.Fprintf(&cg.apiDefs, "\nint32_t %s_%s_release(%s *h, %s_error_t *err) {\n\tchar *emsg = NULL;\n\tsize_t elen = 0;\n\tuint64_t id = (h != NULL) ? h->id : 0;\n\tint32_t st = %s_handle_release(id, %d, &emsg, &elen);\n\tif (st == 0 && h != NULL) {\n\t\th->id = 0;\n\t}\n\tif (st != 0) {\n\t\tc_set_owned_error(err, st, emsg, elen);\n\t} else {\n\t\tc_clear_error(err);\n\t}\n\treturn st;\n}\n",
			cg.p, sanitizeCIdent(hd.Name), hType, cg.p, cg.p, hd.TypeID)
	}
	for _, sd := range s.Structs {
		stName := fmt.Sprintf("%s_%s", cg.p, sanitizeCIdent(sd.Name))
		fmt.Fprintf(&cg.fwdDecls, "typedef struct %s %s_t;\n", stName, stName)
	}
	for _, ud := range s.Unions {
		unName := fmt.Sprintf("%s_%s", cg.p, sanitizeCIdent(ud.Name))
		fmt.Fprintf(&cg.fwdDecls, "typedef struct %s %s_t;\n", unName, unName)
	}

	// Discover and emit all value types in topological inline dependency order.
	for _, sd := range s.Structs {
		bt := s.typeByKey["struct:"+sd.Named.String()]
		if bt != nil {
			cg.emitTypeDef(bt)
		}
	}
	for _, ud := range s.Unions {
		bt := s.typeByKey["union:"+ud.Named.String()]
		if bt != nil {
			cg.emitTypeDef(bt)
		}
	}
	for _, op := range s.AllOps {
		for _, p := range op.Params {
			cg.emitTypeDef(p.Type)
		}
		for _, r := range op.Results {
			cg.emitTypeDef(r)
		}
		if op.Stream != nil {
			cg.emitTypeDef(op.Stream.Elem)
		}
	}
	cg.flushDeferredDefs()
	// Deferred map entry bodies (after value structs/unions are complete).
	for _, op := range s.AllOps {
		for _, p := range op.Params {
			cg.emitDeferredMaps(p.Type)
		}
		for _, r := range op.Results {
			cg.emitDeferredMaps(r)
		}
		if op.Stream != nil {
			cg.emitDeferredMaps(op.Stream.Elem)
		}
	}
	for _, sd := range s.Structs {
		for _, f := range sd.Fields {
			cg.emitDeferredMaps(f.Type)
		}
	}
	for _, ud := range s.Unions {
		for _, v := range ud.Variants {
			cg.emitDeferredMaps(v.Type)
		}
	}

	// Emit function, method, and stream wrappers.
	for _, hd := range s.Handles {
		for _, m := range hd.Methods {
			cg.emitCallable(m)
		}
	}
	for _, fn := range s.Funcs {
		cg.emitCallable(fn)
	}

	hdrBase := s.CPrefix + ".h"
	srcBase := s.CPrefix + ".c"
	pcBase := s.CPrefix + ".pc"
	return &cArtifacts{
		HeaderName: hdrBase,
		SourceName: srcBase,
		PkgCfgName: pcBase,
		Header:     []byte(cg.renderHeader()),
		Source:     []byte(cg.renderSource(hdrBase)),
		PkgConfig:  []byte(cg.renderPkgConfig()),
	}
}

func (cg *cGen) cTypeName(t *bindType) string {
	if name, ok := cg.typeNames[t.Key]; ok {
		return name
	}
	var name string
	switch t.Kind {
	case kindBool:
		name = "bool"
	case kindInt8:
		name = "int8_t"
	case kindInt16:
		name = "int16_t"
	case kindInt32:
		name = "int32_t"
	case kindInt64, kindInt:
		name = "int64_t"
	case kindUint8:
		name = "uint8_t"
	case kindUint16:
		name = "uint16_t"
	case kindUint32:
		name = "uint32_t"
	case kindUint64, kindUint:
		name = "uint64_t"
	case kindFloat32:
		name = "float"
	case kindFloat64:
		name = "double"
	case kindString:
		name = cg.p + "_string_t"
	case kindBytes:
		name = cg.p + "_bytes_t"
	case kindHandle:
		name = fmt.Sprintf("%s_%s_t", cg.p, sanitizeCIdent(t.Handle.Name))
	case kindNonNilPtr:
		return cg.cTypeName(t.Elem)
	case kindStruct:
		name = fmt.Sprintf("%s_%s_t", cg.p, sanitizeCIdent(t.Struct.Name))
	case kindUnion:
		name = fmt.Sprintf("%s_%s_t", cg.p, sanitizeCIdent(t.Union.Name))
	case kindSlice:
		name = fmt.Sprintf("%s_slice_%s_t", cg.p, cg.shortTypeSlug(t.Elem))
	case kindArray:
		name = fmt.Sprintf("%s_array_%d_%s_t", cg.p, t.ArrayLen, cg.shortTypeSlug(t.Elem))
	case kindMap:
		name = fmt.Sprintf("%s_map_%s_%s_t", cg.p, cg.shortTypeSlug(t.MapKey), cg.shortTypeSlug(t.Elem))
	case kindOption:
		name = fmt.Sprintf("%s_opt_%s_t", cg.p, cg.shortTypeSlug(t.Elem))
	}
	// Deduplicate composite typedef names if two distinct Go aliases map to the same slug.
	if t.Kind == kindSlice || t.Kind == kindArray || t.Kind == kindMap || t.Kind == kindOption {
		cand := name
		base := strings.TrimSuffix(name, "_t")
		for seq := 2; cTypeNameUsed(cg.typeNames, t.Key, cand); seq++ {
			cand = fmt.Sprintf("%s_%d_t", base, seq)
		}
		name = cand
	}
	cg.typeNames[t.Key] = name
	return name
}

func cTypeNameUsed(names map[string]string, key, name string) bool {
	for k, existing := range names {
		if k != key && existing == name {
			return true
		}
	}
	return false
}

func (cg *cGen) shortTypeSlug(t *bindType) string {
	switch t.Kind {
	case kindBool:
		return "bool"
	case kindInt8:
		return "i8"
	case kindInt16:
		return "i16"
	case kindInt32:
		return "i32"
	case kindInt64, kindInt:
		return "i64"
	case kindUint8:
		return "u8"
	case kindUint16:
		return "u16"
	case kindUint32:
		return "u32"
	case kindUint64, kindUint:
		return "u64"
	case kindFloat32:
		return "f32"
	case kindFloat64:
		return "f64"
	case kindString:
		return "str"
	case kindBytes:
		return "bytes"
	case kindNonNilPtr:
		return cg.shortTypeSlug(t.Elem)
	case kindStruct:
		return sanitizeCIdent(t.Struct.Name)
	case kindUnion:
		return sanitizeCIdent(t.Union.Name)
	case kindHandle:
		return sanitizeCIdent(t.Handle.Name)
	case kindSlice:
		return "slice_" + cg.shortTypeSlug(t.Elem)
	case kindArray:
		return fmt.Sprintf("arr%d_%s", t.ArrayLen, cg.shortTypeSlug(t.Elem))
	case kindMap:
		return "map_" + cg.shortTypeSlug(t.MapKey) + "_" + cg.shortTypeSlug(t.Elem)
	case kindOption:
		return "opt_" + cg.shortTypeSlug(t.Elem)
	}
	return "val"
}

func cNeedsFree(t *bindType) bool {
	return cNeedsFreeVisited(t, map[string]bool{})
}

func cNeedsFreeVisited(t *bindType, seen map[string]bool) bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case kindString, kindBytes, kindSlice, kindMap:
		return true
	case kindNonNilPtr, kindOption, kindArray:
		return cNeedsFreeVisited(t.Elem, seen)
	case kindStruct:
		if seen[t.Key] {
			return true
		}
		seen[t.Key] = true
		for _, f := range t.Struct.Fields {
			if f.Boxed || cNeedsFreeVisited(f.Type, seen) {
				return true
			}
		}
	case kindUnion:
		if seen[t.Key] {
			return true
		}
		seen[t.Key] = true
		for _, v := range t.Union.Variants {
			if v.Boxed || cNeedsFreeVisited(v.Type, seen) {
				return true
			}
		}
	}
	return false
}

func (cg *cGen) cFreeFuncName(t *bindType) string {
	if t.Kind == kindNonNilPtr {
		return cg.cFreeFuncName(t.Elem)
	}
	ct := cg.cTypeName(t)
	return strings.TrimSuffix(ct, "_t") + "_free"
}

func exportCCompanionDefinitions(header, source string) string {
	seen := map[string]bool{}
	for _, line := range strings.Split(header, "\n") {
		decl := strings.TrimSpace(line)
		if !strings.HasSuffix(decl, ");") || strings.HasPrefix(decl, "static ") || strings.HasPrefix(decl, "typedef ") {
			continue
		}
		if !strings.Contains(decl, "(") {
			continue
		}
		if seen[decl] {
			continue
		}
		seen[decl] = true
		def := "\n" + strings.TrimSuffix(decl, ";") + " {"
		repl := "\nLOGOS_C_EXPORT " + strings.TrimSuffix(decl, ";") + " {"
		source = strings.Replace(source, def, repl, 1)
	}
	return source
}

func (cg *cGen) emitTypeDef(t *bindType) {
	if t == nil {
		return
	}
	if t.Kind == kindNonNilPtr {
		cg.emitTypeDef(t.Elem)
		return
	}
	if cg.emittedDef[t.Key] || cg.emittingDef[t.Key] {
		return
	}
	cg.emittingDef[t.Key] = true
	defer delete(cg.emittingDef, t.Key)

	switch t.Kind {
	case kindSlice:
		// Slice holds Elem* pointer; if Elem is not a forward-declared struct/union, define Elem first.
		if t.Elem.Kind != kindStruct && t.Elem.Kind != kindUnion {
			cg.emitTypeDef(t.Elem)
		}
		cg.emittedDef[t.Key] = true
		ct := cg.cTypeName(t)
		elemCT := cg.cTypeName(t.Elem)
		fmt.Fprintf(&cg.typeDefs, "typedef struct {\n\t%s *data;\n\tsize_t len;\n} %s;\n", elemCT, ct)
		fn := cg.cFreeFuncName(t)
		fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", fn, ct)
		var body strings.Builder
		fmt.Fprintf(&body, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n", fn, ct)
		if cNeedsFree(t.Elem) {
			fmt.Fprintf(&body, "\tfor (size_t i = 0; i < v->len; i++) {\n\t\t%s(&v->data[i]);\n\t}\n", cg.cFreeFuncName(t.Elem))
		}
		body.WriteString("\tfree(v->data);\n\tv->data = NULL;\n\tv->len = 0;\n}\n")
		cg.freeDefs.WriteString(body.String())
		if t.Elem.Kind == kindStruct || t.Elem.Kind == kindUnion {
			cg.queueDeferredDef(t.Elem)
		}

	case kindArray:
		cg.emitTypeDef(t.Elem)
		cg.emittedDef[t.Key] = true
		ct := cg.cTypeName(t)
		elemCT := cg.cTypeName(t.Elem)
		fmt.Fprintf(&cg.typeDefs, "typedef struct {\n\t%s items[%d];\n} %s;\n", elemCT, t.ArrayLen, ct)
		if cNeedsFree(t) {
			fn := cg.cFreeFuncName(t)
			fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", fn, ct)
			fmt.Fprintf(&cg.freeDefs, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n\tfor (size_t i = 0; i < %d; i++) {\n\t\t%s(&v->items[i]);\n\t}\n}\n",
				fn, ct, t.ArrayLen, cg.cFreeFuncName(t.Elem))
		}

	case kindMap:
		cg.emitTypeDef(t.MapKey)
		cg.emittedDef[t.Key] = true
		ct := cg.cTypeName(t)
		stem := strings.TrimSuffix(ct, "_t")
		entryStruct := stem + "_entry"
		entryType := entryStruct + "_t"
		fmt.Fprintf(&cg.fwdDecls, "typedef struct %s %s;\n", entryStruct, entryType)
		fmt.Fprintf(&cg.typeDefs, "typedef struct {\n\t%s *entries;\n\tsize_t len;\n} %s;\n", entryType, ct)
		fn := cg.cFreeFuncName(t)
		fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", fn, ct)
		cg.queueDeferredDef(t.Elem)

	case kindOption:
		cg.emitTypeDef(t.Elem)
		cg.emittedDef[t.Key] = true
		ct := cg.cTypeName(t)
		elemCT := cg.cTypeName(t.Elem)
		fmt.Fprintf(&cg.typeDefs, "typedef struct {\n\tbool present;\n\t%s value;\n} %s;\n", elemCT, ct)
		if cNeedsFree(t) {
			fn := cg.cFreeFuncName(t)
			fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", fn, ct)
			fmt.Fprintf(&cg.freeDefs, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n\tif (v->present) {\n\t\t%s(&v->value);\n\t\tv->present = false;\n\t}\n}\n",
				fn, ct, cg.cFreeFuncName(t.Elem))
		}

	case kindStruct:
		// Emit non-boxed inline dependencies before the struct definition.
		for _, f := range t.Struct.Fields {
			if f.Boxed {
				if f.Type.Kind == kindOption {
					if f.Type.Elem.Kind != kindStruct && f.Type.Elem.Kind != kindUnion {
						cg.emitTypeDef(f.Type.Elem)
					}
				} else if f.Type.Kind != kindStruct && f.Type.Kind != kindUnion {
					cg.emitTypeDef(f.Type)
				}
				continue
			}
			cg.emitTypeDef(f.Type)
		}
		cg.emittedDef[t.Key] = true
		ct := cg.cTypeName(t)
		stTag := strings.TrimSuffix(ct, "_t")
		rawNames := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawNames[i] = f.Name
		}
		fNames := uniqueCIdents(rawNames)
		fmt.Fprintf(&cg.typeDefs, "struct %s {\n", stTag)
		if len(t.Struct.Fields) == 0 {
			cg.typeDefs.WriteString("\tuint8_t _unused;\n")
		} else {
			for i, f := range t.Struct.Fields {
				if f.Boxed {
					inner := f.Type
					if inner.Kind == kindOption {
						inner = inner.Elem
					}
					fmt.Fprintf(&cg.typeDefs, "\t%s *%s;\n", cg.cTypeName(inner), fNames[i])
				} else {
					fmt.Fprintf(&cg.typeDefs, "\t%s %s;\n", cg.cTypeName(f.Type), fNames[i])
				}
			}
		}
		cg.typeDefs.WriteString("};\n")

		if cNeedsFree(t) {
			fn := cg.cFreeFuncName(t)
			fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", fn, ct)
			var fb strings.Builder
			fmt.Fprintf(&fb, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n", fn, ct)
			for i, f := range t.Struct.Fields {
				if f.Boxed {
					inner := f.Type
					if inner.Kind == kindOption {
						inner = inner.Elem
					}
					fb.WriteString("\tif (v->" + fNames[i] + " != NULL) {\n")
					if cNeedsFree(inner) {
						fmt.Fprintf(&fb, "\t\t%s(v->%s);\n", cg.cFreeFuncName(inner), fNames[i])
					}
					fmt.Fprintf(&fb, "\t\tfree(v->%s);\n\t\tv->%s = NULL;\n\t}\n", fNames[i], fNames[i])
				} else if cNeedsFree(f.Type) {
					fmt.Fprintf(&fb, "\t%s(&v->%s);\n", cg.cFreeFuncName(f.Type), fNames[i])
				}
			}
			fb.WriteString("}\n")
			cg.freeDefs.WriteString(fb.String())
		}

		// Ensure boxed target types also get emitted afterwards.
		for _, f := range t.Struct.Fields {
			if f.Boxed {
				if f.Type.Kind == kindOption {
					cg.emitTypeDef(f.Type.Elem)
				} else {
					cg.emitTypeDef(f.Type)
				}
			}
		}

	case kindUnion:
		for _, v := range t.Union.Variants {
			if !v.Boxed {
				cg.emitTypeDef(v.Type)
			}
		}
		cg.emittedDef[t.Key] = true
		ct := cg.cTypeName(t)
		uTag := strings.TrimSuffix(ct, "_t")
		tagEnum := uTag + "_tag_t"
		rawNames := make([]string, len(t.Union.Variants))
		for i, v := range t.Union.Variants {
			rawNames[i] = v.Name
		}
		vNames := uniqueCIdents(rawNames)
		fmt.Fprintf(&cg.typeDefs, "typedef enum {\n\t%s_NONE = 0,\n", strings.ToUpper(uTag))
		enumNames := cg.unionEnumNames(t)
		for i := range t.Union.Variants {
			fmt.Fprintf(&cg.typeDefs, "\t%s = %d,\n", enumNames[i], i+1)
		}
		fmt.Fprintf(&cg.typeDefs, "} %s;\n", tagEnum)
		fmt.Fprintf(&cg.typeDefs, "struct %s {\n\t%s tag;\n\tunion {\n", uTag, tagEnum)
		for i, v := range t.Union.Variants {
			if v.Boxed {
				fmt.Fprintf(&cg.typeDefs, "\t\t%s *%s;\n", cg.cTypeName(v.Type), vNames[i])
			} else {
				fmt.Fprintf(&cg.typeDefs, "\t\t%s %s;\n", cg.cTypeName(v.Type), vNames[i])
			}
		}
		cg.typeDefs.WriteString("\t} as;\n};\n")

		if cNeedsFree(t) {
			fn := cg.cFreeFuncName(t)
			fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", fn, ct)
			var fb strings.Builder
			fmt.Fprintf(&fb, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n\tswitch (v->tag) {\n", fn, ct)
			for i, v := range t.Union.Variants {
				enumConst := enumNames[i]
				fmt.Fprintf(&fb, "\tcase %s:\n", enumConst)
				if v.Boxed {
					fb.WriteString("\t\tif (v->as." + vNames[i] + " != NULL) {\n")
					if cNeedsFree(v.Type) {
						fmt.Fprintf(&fb, "\t\t\t%s(v->as.%s);\n", cg.cFreeFuncName(v.Type), vNames[i])
					}
					fmt.Fprintf(&fb, "\t\t\tfree(v->as.%s);\n\t\t\tv->as.%s = NULL;\n\t\t}\n", vNames[i], vNames[i])
				} else if cNeedsFree(v.Type) {
					fmt.Fprintf(&fb, "\t\t%s(&v->as.%s);\n", cg.cFreeFuncName(v.Type), vNames[i])
				}
				fb.WriteString("\t\tbreak;\n")
			}
			fmt.Fprintf(&fb, "\tdefault:\n\t\tbreak;\n\t}\n\tv->tag = %s_NONE;\n}\n", strings.ToUpper(uTag))
			cg.freeDefs.WriteString(fb.String())
		}

		for _, v := range t.Union.Variants {
			if v.Boxed {
				cg.emitTypeDef(v.Type)
			}
		}
	default:
		cg.emittedDef[t.Key] = true
		_ = cg.cTypeName(t)
	}
}

func (cg *cGen) queueDeferredDef(t *bindType) {
	if t == nil {
		return
	}
	cg.deferredDefs = append(cg.deferredDefs, t)
}

func (cg *cGen) flushDeferredDefs() {
	for len(cg.deferredDefs) > 0 {
		batch := cg.deferredDefs
		cg.deferredDefs = nil
		for _, t := range batch {
			cg.emitTypeDef(t)
		}
	}
}

func (cg *cGen) emitDeferredMaps(t *bindType) {
	if t == nil {
		return
	}
	if t.Kind == kindNonNilPtr || t.Kind == kindSlice || t.Kind == kindArray || t.Kind == kindOption {
		cg.emitDeferredMaps(t.Elem)
		return
	}
	if t.Kind != kindMap || cg.emittedMap[t.Key] {
		return
	}
	cg.emittedMap[t.Key] = true
	cg.emitDeferredMaps(t.MapKey)
	cg.emitDeferredMaps(t.Elem)
	ct := cg.cTypeName(t)
	stem := strings.TrimSuffix(ct, "_t")
	entryStruct := stem + "_entry"
	fmt.Fprintf(&cg.typeDefs, "struct %s {\n\t%s key;\n\t%s value;\n};\n",
		entryStruct, cg.cTypeName(t.MapKey), cg.cTypeName(t.Elem))

	fn := cg.cFreeFuncName(t)
	var fb strings.Builder
	fmt.Fprintf(&fb, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n", fn, ct)
	if cNeedsFree(t.MapKey) || cNeedsFree(t.Elem) {
		fb.WriteString("\tfor (size_t i = 0; i < v->len; i++) {\n")
		if cNeedsFree(t.MapKey) {
			fmt.Fprintf(&fb, "\t\t%s(&v->entries[i].key);\n", cg.cFreeFuncName(t.MapKey))
		}
		if cNeedsFree(t.Elem) {
			fmt.Fprintf(&fb, "\t\t%s(&v->entries[i].value);\n", cg.cFreeFuncName(t.Elem))
		}
		fb.WriteString("\t}\n")
	}
	fb.WriteString("\tfree(v->entries);\n\tv->entries = NULL;\n\tv->len = 0;\n}\n")
	cg.freeDefs.WriteString(fb.String())
}

func (cg *cGen) ensureCCodec(t *bindType) int {
	if t.Kind == kindNonNilPtr {
		return cg.ensureCCodec(t.Elem)
	}
	if id, ok := cg.codecIDs[t.Key]; ok {
		return id
	}
	id := len(cg.codecIDs)
	cg.codecIDs[t.Key] = id
	ct := cg.cTypeName(t)

	fmt.Fprintf(&cg.codecProt, "LOGOS_MAYBE_UNUSED static bool c_enc_%d_at(c_wire_writer_t *w, const %s *v, size_t depth);\n", id, ct)
	fmt.Fprintf(&cg.codecProt, "LOGOS_MAYBE_UNUSED static bool c_dec_%d_at(c_wire_reader_t *r, %s *out, size_t depth);\n", id, ct)
	fmt.Fprintf(&cg.codecProt, "LOGOS_MAYBE_UNUSED static bool c_enc_%d(c_wire_writer_t *w, const %s *v);\n", id, ct)
	fmt.Fprintf(&cg.codecProt, "LOGOS_MAYBE_UNUSED static bool c_dec_%d(c_wire_reader_t *r, %s *out);\n", id, ct)

	enc, dec := cg.cCodecBodies(t, ct)
	fmt.Fprintf(&cg.codecDefs, "\nLOGOS_MAYBE_UNUSED static bool c_enc_%d_at(c_wire_writer_t *w, const %s *v, size_t depth) {\n\tif (depth >= 512u) return false;\n%s\n}\n", id, ct, enc)
	fmt.Fprintf(&cg.codecDefs, "\nLOGOS_MAYBE_UNUSED static bool c_enc_%d(c_wire_writer_t *w, const %s *v) {\n\treturn c_enc_%d_at(w, v, 0u);\n}\n", id, ct, id)
	fmt.Fprintf(&cg.codecDefs, "\nLOGOS_MAYBE_UNUSED static bool c_dec_%d_at(c_wire_reader_t *r, %s *out, size_t depth) {\n\tif (depth >= 512u) return false;\n%s\n}\n", id, ct, dec)
	fmt.Fprintf(&cg.codecDefs, "\nLOGOS_MAYBE_UNUSED static bool c_dec_%d(c_wire_reader_t *r, %s *out) {\n\treturn c_dec_%d_at(r, out, 0u);\n}\n", id, ct, id)
	return id
}

func (cg *cGen) cCodecBodies(t *bindType, ct string) (string, string) {
	switch t.Kind {
	case kindBool:
		return "\treturn c_w_u8(w, *v ? 1u : 0u);",
			"\tuint8_t b = 0;\n\tif (!c_r_u8(r, &b) || b > 1u) return false;\n\t*out = (b != 0u);\n\treturn true;"
	case kindInt8, kindUint8:
		return "\treturn c_w_u8(w, (uint8_t)(*v));",
			fmt.Sprintf("\tuint8_t b = 0;\n\tif (!c_r_u8(r, &b)) return false;\n\t*out = (%s)b;\n\treturn true;", ct)
	case kindInt16, kindUint16:
		return "\treturn c_w_u16(w, (uint16_t)(*v));",
			fmt.Sprintf("\tuint16_t x = 0;\n\tif (!c_r_u16(r, &x)) return false;\n\t*out = (%s)x;\n\treturn true;", ct)
	case kindInt32, kindUint32:
		return "\treturn c_w_u32(w, (uint32_t)(*v));",
			fmt.Sprintf("\tuint32_t x = 0;\n\tif (!c_r_u32(r, &x)) return false;\n\t*out = (%s)x;\n\treturn true;", ct)
	case kindInt64, kindInt, kindUint64, kindUint:
		return "\treturn c_w_u64(w, (uint64_t)(*v));",
			fmt.Sprintf("\tuint64_t x = 0;\n\tif (!c_r_u64(r, &x)) return false;\n\t*out = (%s)x;\n\treturn true;", ct)
	case kindFloat32:
		return "\tuint32_t bits = 0;\n\tmemcpy(&bits, v, 4);\n\treturn c_w_u32(w, bits);",
			"\tuint32_t bits = 0;\n\tif (!c_r_u32(r, &bits)) return false;\n\tmemcpy(out, &bits, 4);\n\treturn true;"
	case kindFloat64:
		return "\tuint64_t bits = 0;\n\tmemcpy(&bits, v, 8);\n\treturn c_w_u64(w, bits);",
			"\tuint64_t bits = 0;\n\tif (!c_r_u64(r, &bits)) return false;\n\tmemcpy(out, &bits, 8);\n\treturn true;"
	case kindHandle:
		return "\treturn c_w_u64(w, v->id);",
			"\tuint64_t id = 0;\n\tif (!c_r_u64(r, &id)) return false;\n\tout->id = id;\n\treturn true;"
	case kindString:
		enc := "\tif (v->len > 0x7fffffffu) return false;\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\treturn c_w_bytes(w, (const uint8_t *)v->data, v->len);"
		dec := "\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n) || (size_t)n > (r->len - r->off)) return false;\n\tchar *buf = (char *)malloc((size_t)n + 1u);\n\tif (buf == NULL) return false;\n\tif (n > 0u) memcpy(buf, r->data + r->off, (size_t)n);\n\tbuf[n] = '\\0';\n\tr->off += (size_t)n;\n\tout->data = buf;\n\tout->len = (size_t)n;\n\treturn true;"
		return enc, dec
	case kindBytes:
		enc := "\tif (v->len > 0x7fffffffu) return false;\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\treturn c_w_bytes(w, v->data, v->len);"
		dec := "\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n) || (size_t)n > (r->len - r->off)) return false;\n\tuint8_t *buf = NULL;\n\tif (n > 0u) {\n\t\tbuf = (uint8_t *)malloc((size_t)n);\n\t\tif (buf == NULL) return false;\n\t\tmemcpy(buf, r->data + r->off, (size_t)n);\n\t}\n\tr->off += (size_t)n;\n\tout->data = buf;\n\tout->len = (size_t)n;\n\treturn true;"
		return enc, dec

	case kindSlice:
		eid := cg.ensureCCodec(t.Elem)
		elemCT := cg.cTypeName(t.Elem)
		if enc, dec, ok := cg.emitCFixedSliceCodec(t.Elem, elemCT, eid); ok {
			return enc, dec
		}
		enc := fmt.Sprintf("\tif (v->len > 0x7fffffffu) return false;\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\tfor (size_t i = 0; i < v->len; i++) {\n\t\tif (!c_enc_%d_at(w, &v->data[i], depth+1u)) return false;\n\t}\n\treturn true;", eid)
		freeLoop := ""
		if cNeedsFree(t.Elem) {
			freeLoop = fmt.Sprintf("\t\t\tfor (size_t j = 0; j < i; j++) %s(&arr[j]);\n", cg.cFreeFuncName(t.Elem))
		}
		countGuard := "n > 1048576u"
		if mw := minWireSize(t.Elem); mw == 1 {
			countGuard = "(size_t)n > (r->len - r->off)"
		} else if mw > 1 {
			countGuard = fmt.Sprintf("(size_t)n > (r->len - r->off) / %du", mw)
		}
		dec := fmt.Sprintf("\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n)) return false;\n\tout->data = NULL;\n\tout->len = 0;\n\tif (n == 0u) return true;\n\tif (%s) return false;\n\t%s *arr = (%s *)calloc((size_t)n, sizeof(%s));\n\tif (arr == NULL) return false;\n\tfor (size_t i = 0; i < (size_t)n; i++) {\n\t\tif (!c_dec_%d_at(r, &arr[i], depth+1u)) {\n%s\t\t\tfree(arr);\n\t\t\treturn false;\n\t\t}\n\t}\n\tout->data = arr;\n\tout->len = (size_t)n;\n\treturn true;",
			countGuard, elemCT, elemCT, elemCT, eid, freeLoop)
		return enc, dec

	case kindArray:
		if t.Elem.Kind == kindUint8 {
			enc := fmt.Sprintf("\treturn c_w_bytes(w, v->items, %du);", t.ArrayLen)
			dec := fmt.Sprintf("\tif ((r->len - r->off) < %du) return false;\n\tmemcpy(out->items, r->data + r->off, %du);\n\tr->off += %du;\n\treturn true;", t.ArrayLen, t.ArrayLen, t.ArrayLen)
			return enc, dec
		}
		eid := cg.ensureCCodec(t.Elem)
		enc := fmt.Sprintf("\tfor (size_t i = 0; i < %du; i++) {\n\t\tif (!c_enc_%d_at(w, &v->items[i], depth+1u)) return false;\n\t}\n\treturn true;", t.ArrayLen, eid)
		freePartial := ""
		if cNeedsFree(t.Elem) {
			freePartial = fmt.Sprintf("\t\t\tfor (size_t j = 0; j < i; j++) %s(&out->items[j]);\n", cg.cFreeFuncName(t.Elem))
		}
		dec := fmt.Sprintf("\tmemset(out, 0, sizeof(*out));\n\tfor (size_t i = 0; i < %du; i++) {\n\t\tif (!c_dec_%d_at(r, &out->items[i], depth+1u)) {\n%s\t\t\treturn false;\n\t\t}\n\t}\n\treturn true;", t.ArrayLen, eid, freePartial)
		return enc, dec

	case kindMap:
		kid := cg.ensureCCodec(t.MapKey)
		vid := cg.ensureCCodec(t.Elem)
		entryType := strings.TrimSuffix(ct, "_t") + "_entry_t"
		enc := fmt.Sprintf("\tif (v->len > 0x7fffffffu) return false;\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\tfor (size_t i = 0; i < v->len; i++) {\n\t\tif (!c_enc_%d_at(w, &v->entries[i].key, depth+1u)) return false;\n\t\tif (!c_enc_%d_at(w, &v->entries[i].value, depth+1u)) return false;\n\t}\n\treturn true;", kid, vid)
		var cleanup strings.Builder
		if cNeedsFree(t.MapKey) || cNeedsFree(t.Elem) {
			cleanup.WriteString("\t\t\tfor (size_t j = 0; j < i; j++) {\n")
			if cNeedsFree(t.MapKey) {
				fmt.Fprintf(&cleanup, "\t\t\t\t%s(&arr[j].key);\n", cg.cFreeFuncName(t.MapKey))
			}
			if cNeedsFree(t.Elem) {
				fmt.Fprintf(&cleanup, "\t\t\t\t%s(&arr[j].value);\n", cg.cFreeFuncName(t.Elem))
			}
			cleanup.WriteString("\t\t\t}\n")
		}
		keyFailCleanup := ""
		if cNeedsFree(t.MapKey) {
			keyFailCleanup = fmt.Sprintf("\t\t\t%s(&arr[i].key);\n", cg.cFreeFuncName(t.MapKey))
		}
		mapGuard := "n > 1048576u"
		if mw := minWireSize(t.MapKey) + minWireSize(t.Elem); mw == 1 {
			mapGuard = "(size_t)n > (r->len - r->off)"
		} else if mw > 1 {
			mapGuard = fmt.Sprintf("(size_t)n > (r->len - r->off) / %du", mw)
		}
		dec := fmt.Sprintf("\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n)) return false;\n\tout->entries = NULL;\n\tout->len = 0;\n\tif (n == 0u) return true;\n\tif (%s) return false;\n\t%s *arr = (%s *)calloc((size_t)n, sizeof(%s));\n\tif (arr == NULL) return false;\n\tfor (size_t i = 0; i < (size_t)n; i++) {\n\t\tif (!c_dec_%d_at(r, &arr[i].key, depth+1u)) {\n%s\t\t\tfree(arr);\n\t\t\treturn false;\n\t\t}\n\t\tif (!c_dec_%d_at(r, &arr[i].value, depth+1u)) {\n%s%s\t\t\tfree(arr);\n\t\t\treturn false;\n\t\t}\n\t}\n\tout->entries = arr;\n\tout->len = (size_t)n;\n\treturn true;",
			mapGuard, entryType, entryType, entryType, kid, cleanup.String(), vid, keyFailCleanup, cleanup.String())
		return enc, dec

	case kindOption:
		eid := cg.ensureCCodec(t.Elem)
		enc := fmt.Sprintf("\tif (!v->present) return c_w_u8(w, 0u);\n\tif (!c_w_u8(w, 1u)) return false;\n\treturn c_enc_%d_at(w, &v->value, depth+1u);", eid)
		dec := fmt.Sprintf("\tmemset(out, 0, sizeof(*out));\n\tuint8_t b = 0;\n\tif (!c_r_u8(r, &b) || b > 1u) return false;\n\tif (b == 0u) {\n\t\tout->present = false;\n\t\treturn true;\n\t}\n\tout->present = true;\n\tif (!c_dec_%d_at(r, &out->value, depth+1u)) {\n\t\tout->present = false;\n\t\treturn false;\n\t}\n\treturn true;", eid)
		return enc, dec

	case kindStruct:
		if len(t.Struct.Fields) == 0 {
			return "\t(void)w;\n\t(void)v;\n\treturn true;", "\t(void)r;\n\tmemset(out, 0, sizeof(*out));\n\treturn true;"
		}
		rawNames := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawNames[i] = f.Name
		}
		fNames := uniqueCIdents(rawNames)
		var enc, dec strings.Builder
		dec.WriteString("\tmemset(out, 0, sizeof(*out));\n")
		failCleanup := ""
		if cNeedsFree(t) {
			failCleanup = fmt.Sprintf("\t\t%s(out);\n", cg.cFreeFuncName(t))
		}
		for i, f := range t.Struct.Fields {
			fn := fNames[i]
			if f.Boxed && f.Type.Kind == kindOption {
				inner := f.Type.Elem
				iid := cg.ensureCCodec(inner)
				innerCT := cg.cTypeName(inner)
				fmt.Fprintf(&enc, "\tif (v->%s == NULL) {\n\t\tif (!c_w_u8(w, 0u)) return false;\n\t} else {\n\t\tif (!c_w_u8(w, 1u) || !c_enc_%d_at(w, v->%s, depth+2u)) return false;\n\t}\n", fn, iid, fn)
				fmt.Fprintf(&dec, "\t{\n\t\tuint8_t b = 0;\n\t\tif (!c_r_u8(r, &b) || b > 1u) {\n%s\t\t\treturn false;\n\t\t}\n\t\tif (b == 1u) {\n\t\t\t%s *box = (%s *)calloc(1u, sizeof(%s));\n\t\t\tif (box == NULL || !c_dec_%d_at(r, box, depth+2u)) {\n\t\t\t\tfree(box);\n%s\t\t\t\treturn false;\n\t\t\t}\n\t\t\tout->%s = box;\n\t\t}\n\t}\n",
					failCleanup, innerCT, innerCT, innerCT, iid, failCleanup, fn)
			} else if f.Boxed {
				iid := cg.ensureCCodec(f.Type)
				innerCT := cg.cTypeName(f.Type)
				fmt.Fprintf(&enc, "\tif (v->%s == NULL || !c_enc_%d_at(w, v->%s, depth+1u)) return false;\n", fn, iid, fn)
				fmt.Fprintf(&dec, "\t{\n\t\t%s *box = (%s *)calloc(1u, sizeof(%s));\n\t\tif (box == NULL || !c_dec_%d_at(r, box, depth+1u)) {\n\t\t\tfree(box);\n%s\t\t\treturn false;\n\t\t}\n\t\tout->%s = box;\n\t}\n",
					innerCT, innerCT, innerCT, iid, failCleanup, fn)
			} else {
				fid := cg.ensureCCodec(f.Type)
				fmt.Fprintf(&enc, "\tif (!c_enc_%d_at(w, &v->%s, depth+1u)) return false;\n", fid, fn)
				fmt.Fprintf(&dec, "\tif (!c_dec_%d_at(r, &out->%s, depth+1u)) {\n%s\t\treturn false;\n\t}\n", fid, fn, failCleanup)
			}
		}
		enc.WriteString("\treturn true;")
		dec.WriteString("\treturn true;")
		return enc.String(), dec.String()

	case kindUnion:
		uTag := strings.TrimSuffix(ct, "_t")
		tagEnum := uTag + "_tag_t"
		rawNames := make([]string, len(t.Union.Variants))
		for i, v := range t.Union.Variants {
			rawNames[i] = v.Name
		}
		vNames := uniqueCIdents(rawNames)
		var enc, dec strings.Builder
		enc.WriteString("\tswitch (v->tag) {\n")
		dec.WriteString("\tmemset(out, 0, sizeof(*out));\n\tuint32_t tag = 0;\n\tif (!c_r_u32(r, &tag)) return false;\n\tswitch (tag) {\n")
		enumNames := cg.unionEnumNames(t)
		for i, v := range t.Union.Variants {
			vid := cg.ensureCCodec(v.Type)
			enumConst := enumNames[i]
			vn := vNames[i]
			fmt.Fprintf(&enc, "\tcase %s:\n\t\tif (!c_w_u32(w, %du)) return false;\n", enumConst, i+1)
			if v.Boxed {
				fmt.Fprintf(&enc, "\t\treturn v->as.%s != NULL && c_enc_%d_at(w, v->as.%s, depth+1u);\n", vn, vid, vn)
			} else {
				fmt.Fprintf(&enc, "\t\treturn c_enc_%d_at(w, &v->as.%s, depth+1u);\n", vid, vn)
			}
			fmt.Fprintf(&dec, "\tcase %du:\n\t\tout->tag = (%s)%s;\n", i+1, tagEnum, enumConst)
			if v.Boxed {
				vCT := cg.cTypeName(v.Type)
				fmt.Fprintf(&dec, "\t\tout->as.%s = (%s *)calloc(1u, sizeof(%s));\n\t\tif (out->as.%s == NULL || !c_dec_%d_at(r, out->as.%s, depth+1u)) {\n\t\t\tfree(out->as.%s);\n\t\t\tout->as.%s = NULL;\n\t\t\tout->tag = %s_NONE;\n\t\t\treturn false;\n\t\t}\n\t\treturn true;\n",
					vn, vCT, vCT, vn, vid, vn, vn, vn, strings.ToUpper(uTag))
			} else {
				fmt.Fprintf(&dec, "\t\tif (!c_dec_%d_at(r, &out->as.%s, depth+1u)) {\n\t\t\tout->tag = %s_NONE;\n\t\t\treturn false;\n\t\t}\n\t\treturn true;\n", vid, vn, strings.ToUpper(uTag))
			}
		}
		enc.WriteString("\tdefault:\n\t\treturn false;\n\t}")
		dec.WriteString("\tdefault:\n\t\treturn false;\n\t}")
		return enc.String(), dec.String()
	}
	return "\treturn false;", "\treturn false;"
}

func (cg *cGen) emitCFixedSliceCodec(elem *bindType, elemCT string, eid int) (enc, dec string, ok bool) {
	switch elem.Kind {
	case kindBool:
		enc = "\tif (v->len > 0x7fffffffu) return false;\n\tif (v->len > 0u && (v->data == NULL || depth + 1u >= 512u)) return false;\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\tif (v->len == 0u) return true;\n\tif (!c_w_reserve(w, v->len)) return false;\n\tuint8_t *dst = w->data + w->len;\n\tfor (size_t i = 0; i < v->len; i++) dst[i] = v->data[i] ? 1u : 0u;\n\tw->len += v->len;\n\treturn true;"
		dec = "\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n)) return false;\n\tout->data = NULL;\n\tout->len = 0;\n\tif (n == 0u) return true;\n\tif (depth + 1u >= 512u || (size_t)n > (r->len - r->off)) return false;\n\tbool *arr = (bool *)malloc((size_t)n * sizeof(bool));\n\tif (arr == NULL) return false;\n\tconst uint8_t *src = r->data + r->off;\n\tfor (size_t i = 0; i < (size_t)n; i++) {\n\t\tif (src[i] > 1u) {\n\t\t\tfree(arr);\n\t\t\treturn false;\n\t\t}\n\t\tarr[i] = (src[i] != 0u);\n\t}\n\tr->off += (size_t)n;\n\tout->data = arr;\n\tout->len = (size_t)n;\n\treturn true;"
		return enc, dec, true
	case kindInt8, kindUint8:
		enc = "\tif (v->len > 0x7fffffffu) return false;\n\tif (v->len > 0u && (v->data == NULL || depth + 1u >= 512u)) return false;\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\treturn c_w_bytes(w, (const uint8_t *)v->data, v->len);"
		dec = fmt.Sprintf("\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n)) return false;\n\tout->data = NULL;\n\tout->len = 0;\n\tif (n == 0u) return true;\n\tif (depth + 1u >= 512u || (size_t)n > (r->len - r->off)) return false;\n\t%s *arr = (%s *)malloc((size_t)n);\n\tif (arr == NULL) return false;\n\tmemcpy(arr, r->data + r->off, (size_t)n);\n\tr->off += (size_t)n;\n\tout->data = arr;\n\tout->len = (size_t)n;\n\treturn true;", elemCT, elemCT)
		return enc, dec, true
	}

	var width int
	switch elem.Kind {
	case kindInt16, kindUint16:
		width = 2
	case kindInt32, kindUint32, kindFloat32:
		width = 4
	case kindInt64, kindInt, kindUint64, kindUint, kindFloat64:
		width = 8
	default:
		return "", "", false
	}
	enc = fmt.Sprintf("\tif (v->len > 0x7fffffffu) return false;\n\tif (v->len > 0u && (v->data == NULL || depth + 1u >= 512u)) return false;\n#if LOGOS_WIRE_LITTLE_ENDIAN\n\t_Static_assert(sizeof(%s) == %du, \"unexpected scalar width\");\n\tif (v->len > (((size_t)-1) - 4u) / %du) return false;\n\tsize_t byte_len = v->len * %du;\n\tif (!c_w_reserve(w, 4u + byte_len)) return false;\n\tuint32_t n32 = (uint32_t)v->len;\n\tmemcpy(w->data + w->len, &n32, 4u);\n\tw->len += 4u;\n\tif (byte_len > 0u) {\n\t\tmemcpy(w->data + w->len, v->data, byte_len);\n\t\tw->len += byte_len;\n\t}\n\treturn true;\n#else\n\tif (!c_w_u32(w, (uint32_t)v->len)) return false;\n\tfor (size_t i = 0; i < v->len; i++) {\n\t\tif (!c_enc_%d_at(w, &v->data[i], depth+1u)) return false;\n\t}\n\treturn true;\n#endif",
		elemCT, width, width, width, eid)
	dec = fmt.Sprintf("\tuint32_t n = 0;\n\tif (!c_r_u32(r, &n)) return false;\n\tout->data = NULL;\n\tout->len = 0;\n\tif (n == 0u) return true;\n\tif (depth + 1u >= 512u || (size_t)n > (r->len - r->off) / %du) return false;\n#if LOGOS_WIRE_LITTLE_ENDIAN\n\t_Static_assert(sizeof(%s) == %du, \"unexpected scalar width\");\n\tsize_t byte_len = (size_t)n * %du;\n\t%s *arr = (%s *)malloc(byte_len);\n\tif (arr == NULL) return false;\n\tmemcpy(arr, r->data + r->off, byte_len);\n\tr->off += byte_len;\n\tout->data = arr;\n\tout->len = (size_t)n;\n\treturn true;\n#else\n\t%s *arr = (%s *)calloc((size_t)n, sizeof(%s));\n\tif (arr == NULL) return false;\n\tfor (size_t i = 0; i < (size_t)n; i++) {\n\t\tif (!c_dec_%d_at(r, &arr[i], depth+1u)) {\n\t\t\tfree(arr);\n\t\t\treturn false;\n\t\t}\n\t}\n\tout->data = arr;\n\tout->len = (size_t)n;\n\treturn true;\n#endif",
		width, elemCT, width, width, elemCT, elemCT, elemCT, elemCT, elemCT, eid)
	return enc, dec, true
}

func cSymbolMap(s *nativeSchema) map[*bindFunc]string {
	p := s.CPrefix
	used := map[string]bool{
		p + "_free":           true,
		p + "_handle_release": true,
		p + "_token_new":      true,
		p + "_token_cancel":   true,
		p + "_token_close":    true,
		p + "_stream_next":    true,
		p + "_stream_close":   true,
		p + "_call":           true,
		p + "_error_clear":    true,
		p + "_string_free":    true,
		p + "_bytes_free":     true,
		p + "_cancel_new":     true,
		p + "_cancel_trigger": true,
		p + "_cancel_close":   true,
		p + "_str":            true,
		p + "_bytes_view":     true,
	}
	for _, hd := range s.Handles {
		used[fmt.Sprintf("%s_%s_release", p, sanitizeCIdent(hd.Name))] = true
	}
	for _, sd := range s.Structs {
		used[fmt.Sprintf("%s_%s_free", p, sanitizeCIdent(sd.Name))] = true
	}
	for _, ud := range s.Unions {
		used[fmt.Sprintf("%s_%s_free", p, sanitizeCIdent(ud.Name))] = true
	}
	for _, op := range s.AllOps {
		if op.FastSym != "" {
			used[op.FastSym] = true
		}
	}
	out := make(map[*bindFunc]string, len(s.AllOps))
	assign := func(op *bindFunc) {
		var base string
		if op.Recv != nil {
			base = fmt.Sprintf("%s_%s_%s", p, sanitizeCIdent(op.Recv.Name), snakeIdent(op.Name))
		} else {
			base = fmt.Sprintf("%s_%s", p, snakeIdent(op.Name))
		}
		cand := base
		for seq := 1; ; seq++ {
			clash := used[cand]
			if op.Stream != nil && (used[cand+"_next"] || used[cand+"_close"]) {
				clash = true
			}
			if !clash {
				break
			}
			if seq == 1 {
				cand = base + "_fn"
			} else {
				cand = fmt.Sprintf("%s_fn%d", base, seq)
			}
		}
		used[cand] = true
		if op.Stream != nil {
			used[cand+"_next"] = true
			used[cand+"_close"] = true
		}
		out[op] = cand
	}
	for _, hd := range s.Handles {
		for _, m := range hd.Methods {
			assign(m)
		}
	}
	for _, fn := range s.Funcs {
		assign(fn)
	}
	return out
}

func (cg *cGen) cFuncBaseName(op *bindFunc) string {
	return cg.opNames[op]
}

func (cg *cGen) fastABICType(t *bindType) string {
	switch t.Kind {
	case kindBool, kindUint8:
		return "uint8_t"
	case kindInt8:
		return "int8_t"
	case kindInt16:
		return "int16_t"
	case kindUint16:
		return "uint16_t"
	case kindInt32:
		return "int32_t"
	case kindUint32:
		return "uint32_t"
	case kindInt64, kindInt:
		return "int64_t"
	case kindUint64, kindUint, kindHandle:
		return "uint64_t"
	case kindFloat32:
		return "float"
	case kindFloat64:
		return "double"
	}
	return "uint64_t"
}

func passByPtrInC(t *bindType) bool {
	if t.Kind == kindNonNilPtr {
		return passByPtrInC(t.Elem)
	}
	switch t.Kind {
	case kindStruct, kindUnion, kindArray, kindOption:
		return true
	}
	return false
}

func (cg *cGen) emitCallable(op *bindFunc) {
	fnName := cg.cFuncBaseName(op)
	rawPNames := make([]string, len(op.Params))
	for i, p := range op.Params {
		rawPNames[i] = p.Name
	}
	pNames := uniqueCIdents(rawPNames)
	// Avoid clashing with fixed wrapper argument names.
	for i, pn := range pNames {
		switch pn {
		case "self", "token", "out", "out_stream", "err":
			pNames[i] = pn + "_arg"
		}
	}

	var sigArgs []string
	if op.Recv != nil {
		sigArgs = append(sigArgs, fmt.Sprintf("%s_%s_t self", cg.p, sanitizeCIdent(op.Recv.Name)))
	}
	if op.WithContext {
		sigArgs = append(sigArgs, fmt.Sprintf("%s_token_t token", cg.p))
	}
	for i, p := range op.Params {
		ct := cg.cTypeName(p.Type)
		if passByPtrInC(p.Type) {
			sigArgs = append(sigArgs, fmt.Sprintf("const %s *%s", ct, pNames[i]))
		} else {
			sigArgs = append(sigArgs, fmt.Sprintf("%s %s", ct, pNames[i]))
		}
	}

	if op.Stream != nil {
		cg.emitStreamCallable(op, fnName, pNames, sigArgs)
		return
	}

	var resType string
	if len(op.Results) == 1 {
		resType = cg.cTypeName(op.Results[0])
		sigArgs = append(sigArgs, fmt.Sprintf("%s *out", resType))
	} else if len(op.Results) >= 2 {
		resType = fnName + "_result_t"
		fmt.Fprintf(&cg.typeDefs, "typedef struct {\n")
		needsResFree := false
		for i, rt := range op.Results {
			fmt.Fprintf(&cg.typeDefs, "\t%s r%d;\n", cg.cTypeName(rt), i)
			if cNeedsFree(rt) {
				needsResFree = true
			}
		}
		fmt.Fprintf(&cg.typeDefs, "} %s;\n", resType)
		if needsResFree {
			freeFn := strings.TrimSuffix(resType, "_t") + "_free"
			fmt.Fprintf(&cg.freeProtos, "void %s(%s *v);\n", freeFn, resType)
			var fb strings.Builder
			fmt.Fprintf(&fb, "\nvoid %s(%s *v) {\n\tif (v == NULL) return;\n", freeFn, resType)
			for i, rt := range op.Results {
				if cNeedsFree(rt) {
					fmt.Fprintf(&fb, "\t%s(&v->r%d);\n", cg.cFreeFuncName(rt), i)
				}
			}
			fb.WriteString("}\n")
			cg.freeDefs.WriteString(fb.String())
		}
		sigArgs = append(sigArgs, fmt.Sprintf("%s *out", resType))
	}
	sigArgs = append(sigArgs, fmt.Sprintf("%s_error_t *err", cg.p))

	sig := fmt.Sprintf("int32_t %s(%s)", fnName, strings.Join(sigArgs, ", "))
	cg.apiProtos.WriteString(sig + ";\n")

	if op.FastSym != "" {
		cg.emitFastCCallable(op, sig, pNames)
		return
	}

	var body strings.Builder
	fmt.Fprintf(&body, "\n%s {\n\tc_clear_error(err);\n", sig)
	if len(op.Results) >= 1 {
		body.WriteString("\tif (out != NULL) memset(out, 0, sizeof(*out));\n")
	}
	body.WriteString("\tuint8_t in_stack[1024];\n\tc_wire_writer_t w;\n\tc_w_init(&w, in_stack, sizeof(in_stack));\n")
	if op.Recv != nil {
		body.WriteString("\tif (!c_w_u64(&w, self.id)) {\n\t\tc_w_free(&w);\n\t\tc_set_literal_error(err, 4, \"failed to encode receiver\");\n\t\treturn 4;\n\t}\n")
	}
	for i, p := range op.Params {
		cid := cg.ensureCCodec(p.Type)
		argPtr := "&" + pNames[i]
		if passByPtrInC(p.Type) {
			fmt.Fprintf(&body, "\tif (%s == NULL || !c_enc_%d(&w, %s)) {\n\t\tc_w_free(&w);\n\t\tc_set_literal_error(err, 4, \"failed to encode argument %d\");\n\t\treturn 4;\n\t}\n", pNames[i], cid, pNames[i], i)
		} else {
			fmt.Fprintf(&body, "\tif (!c_enc_%d(&w, %s)) {\n\t\tc_w_free(&w);\n\t\tc_set_literal_error(err, 4, \"failed to encode argument %d\");\n\t\treturn 4;\n\t}\n", cid, argPtr, i)
		}
	}
	tokExpr := "0u"
	if op.WithContext {
		tokExpr = "token.id"
	}
	fmt.Fprintf(&body, "\tuint8_t out_stack[1024];\n\tuint8_t *out_ptr = NULL;\n\tsize_t out_len = 0;\n\tint32_t st = %s_call(%d, %s, w.data, w.len, out_stack, sizeof(out_stack), &out_ptr, &out_len);\n\tc_w_free(&w);\n", cg.p, op.OpID, tokExpr)
	fmt.Fprintf(&body, "\tif (st != 0) {\n\t\tc_set_wire_error(err, st, out_ptr, out_len, out_stack);\n\t\treturn st;\n\t}\n")
	if len(op.Results) == 0 {
		fmt.Fprintf(&body, "\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\treturn 0;\n}\n", cg.p)
	} else {
		body.WriteString("\tc_wire_reader_t r = { out_ptr, out_len, 0 };\n")
		if len(op.Results) == 1 {
			rcid := cg.ensureCCodec(op.Results[0])
			fmt.Fprintf(&body, "\t%s tmp;\n\tmemset(&tmp, 0, sizeof(tmp));\n\tif (!c_dec_%d(&r, &tmp) || r.off != r.len) {\n", resType, rcid)
			if cNeedsFree(op.Results[0]) {
				fmt.Fprintf(&body, "\t\t%s(&tmp);\n", cg.cFreeFuncName(op.Results[0]))
			}
			if op.Results[0].Kind == kindHandle {
				fmt.Fprintf(&body, "\t\tc_release_discarded_%s_handle(tmp.id, %d);\n", cg.p, op.Results[0].Handle.TypeID)
			}
			fmt.Fprintf(&body, "\t\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\t\tc_set_literal_error(err, 4, \"failed to decode result\");\n\t\treturn 4;\n\t}\n\tif (out != NULL) {\n\t\t*out = tmp;\n\t}", cg.p)
			if op.Results[0].Kind == kindHandle {
				fmt.Fprintf(&body, " else {\n\t\tc_release_discarded_%s_handle(tmp.id, %d);\n\t}", cg.p, op.Results[0].Handle.TypeID)
			} else if cNeedsFree(op.Results[0]) {
				fmt.Fprintf(&body, " else {\n\t\t%s(&tmp);\n\t}", cg.cFreeFuncName(op.Results[0]))
			}
			fmt.Fprintf(&body, "\n\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\treturn 0;\n}\n", cg.p)
		} else {
			fmt.Fprintf(&body, "\t%s tmp;\n\tmemset(&tmp, 0, sizeof(tmp));\n\tbool ok = true;\n", resType)
			for i, rt := range op.Results {
				rcid := cg.ensureCCodec(rt)
				fmt.Fprintf(&body, "\tif (ok && !c_dec_%d(&r, &tmp.r%d)) ok = false;\n", rcid, i)
			}
			body.WriteString("\tif (!ok || r.off != r.len) {\n")
			for i, rt := range op.Results {
				if cNeedsFree(rt) {
					fmt.Fprintf(&body, "\t\t%s(&tmp.r%d);\n", cg.cFreeFuncName(rt), i)
				}
				if rt.Kind == kindHandle {
					fmt.Fprintf(&body, "\t\tc_release_discarded_%s_handle(tmp.r%d.id, %d);\n", cg.p, i, rt.Handle.TypeID)
				}
			}
			fmt.Fprintf(&body, "\t\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\t\tc_set_literal_error(err, 4, \"failed to decode result tuple\");\n\t\treturn 4;\n\t}\n\tif (out != NULL) {\n\t\t*out = tmp;\n\t} else {\n", cg.p)
			for i, rt := range op.Results {
				if cNeedsFree(rt) {
					fmt.Fprintf(&body, "\t\t%s(&tmp.r%d);\n", cg.cFreeFuncName(rt), i)
				}
				if rt.Kind == kindHandle {
					fmt.Fprintf(&body, "\t\tc_release_discarded_%s_handle(tmp.r%d.id, %d);\n", cg.p, i, rt.Handle.TypeID)
				}
			}
			fmt.Fprintf(&body, "\t}\n\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\treturn 0;\n}\n", cg.p)
		}
	}
	cg.apiDefs.WriteString(body.String())
}

func (cg *cGen) emitFastCCallable(op *bindFunc, sig string, pNames []string) {
	var extParams []string
	var callArgs []string
	if op.Recv != nil {
		extParams = append(extParams, "uint64_t")
		callArgs = append(callArgs, "self.id")
	}
	for i, p := range op.Params {
		extParams = append(extParams, cg.fastABICType(p.Type))
		switch p.Type.Kind {
		case kindBool:
			callArgs = append(callArgs, fmt.Sprintf("(%s ? 1u : 0u)", pNames[i]))
		case kindHandle:
			callArgs = append(callArgs, pNames[i]+".id")
		default:
			callArgs = append(callArgs, pNames[i])
		}
	}
	if len(op.Results) == 1 {
		extParams = append(extParams, cg.fastABICType(op.Results[0])+" *")
		callArgs = append(callArgs, "(out == NULL ? NULL : &fast_out)")
	}
	extParams = append(extParams, "char **", "size_t *")
	callArgs = append(callArgs, "&emsg", "&elen")

	fmt.Fprintf(&cg.extProtos, "extern int32_t %s(%s);\n", op.FastSym, strings.Join(extParams, ", "))

	var body strings.Builder
	fmt.Fprintf(&body, "\n%s {\n\tc_clear_error(err);\n\tchar *emsg = NULL;\n\tsize_t elen = 0;\n", sig)
	if len(op.Results) == 1 {
		fmt.Fprintf(&body, "\t%s fast_out = 0;\n", cg.fastABICType(op.Results[0]))
	}
	fmt.Fprintf(&body, "\tint32_t st = %s(%s);\n", op.FastSym, strings.Join(callArgs, ", "))
	body.WriteString("\tif (st != 0) {\n\t\tc_set_owned_error(err, st, emsg, elen);\n\t\treturn st;\n\t}\n")
	if len(op.Results) == 1 {
		rt := op.Results[0]
		switch rt.Kind {
		case kindBool:
			body.WriteString("\tif (out != NULL) *out = (fast_out != 0u);\n")
		case kindHandle:
			body.WriteString("\tif (out != NULL) out->id = fast_out;\n")
		default:
			body.WriteString("\tif (out != NULL) *out = fast_out;\n")
		}
	}
	body.WriteString("\treturn 0;\n}\n")
	cg.apiDefs.WriteString(body.String())
}

func (cg *cGen) emitStreamCallable(op *bindFunc, fnName string, pNames, sigArgs []string) {
	streamType := fnName + "_stream_t"
	elemCT := cg.cTypeName(op.Stream.Elem)
	ecid := cg.ensureCCodec(op.Stream.Elem)

	fmt.Fprintf(&cg.typeDefs, "typedef struct { uint64_t id; } %s;\n", streamType)

	openArgs := append([]string{}, sigArgs...)
	openArgs = append(openArgs, fmt.Sprintf("%s *out_stream", streamType), fmt.Sprintf("%s_error_t *err", cg.p))
	openSig := fmt.Sprintf("int32_t %s(%s)", fnName, strings.Join(openArgs, ", "))
	nextSig := fmt.Sprintf("int32_t %s_next(%s *stream, %s *out_item, bool *has_item, %s_error_t *err)", fnName, streamType, elemCT, cg.p)
	closeSig := fmt.Sprintf("void %s_close(%s *stream)", fnName, streamType)

	cg.apiProtos.WriteString(openSig + ";\n")
	cg.apiProtos.WriteString(nextSig + ";\n")
	cg.apiProtos.WriteString(closeSig + ";\n")

	var body strings.Builder
	fmt.Fprintf(&body, "\n%s {\n\tc_clear_error(err);\n\tif (out_stream != NULL) out_stream->id = 0;\n", openSig)
	body.WriteString("\tuint8_t in_stack[1024];\n\tc_wire_writer_t w;\n\tc_w_init(&w, in_stack, sizeof(in_stack));\n")
	if op.Recv != nil {
		body.WriteString("\tif (!c_w_u64(&w, self.id)) {\n\t\tc_w_free(&w);\n\t\tc_set_literal_error(err, 4, \"failed to encode receiver\");\n\t\treturn 4;\n\t}\n")
	}
	for i, p := range op.Params {
		cid := cg.ensureCCodec(p.Type)
		if passByPtrInC(p.Type) {
			fmt.Fprintf(&body, "\tif (%s == NULL || !c_enc_%d(&w, %s)) {\n\t\tc_w_free(&w);\n\t\tc_set_literal_error(err, 4, \"failed to encode argument %d\");\n\t\treturn 4;\n\t}\n", pNames[i], cid, pNames[i], i)
		} else {
			fmt.Fprintf(&body, "\tif (!c_enc_%d(&w, &%s)) {\n\t\tc_w_free(&w);\n\t\tc_set_literal_error(err, 4, \"failed to encode argument %d\");\n\t\treturn 4;\n\t}\n", cid, pNames[i], i)
		}
	}
	tokExpr := "0u"
	if op.WithContext {
		tokExpr = "token.id"
	}
	fmt.Fprintf(&body, "\tuint8_t out_stack[32];\n\tuint8_t *out_ptr = NULL;\n\tsize_t out_len = 0;\n\tint32_t st = %s_call(%d, %s, w.data, w.len, out_stack, sizeof(out_stack), &out_ptr, &out_len);\n\tc_w_free(&w);\n", cg.p, op.OpID, tokExpr)
	body.WriteString("\tif (st != 0) {\n\t\tc_set_wire_error(err, st, out_ptr, out_len, out_stack);\n\t\treturn st;\n\t}\n")
	fmt.Fprintf(&body, "\tc_wire_reader_t r = { out_ptr, out_len, 0 };\n\tuint64_t sid = 0;\n\tif (!c_r_u64(&r, &sid) || r.off != r.len) {\n\t\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\t\tc_set_literal_error(err, 4, \"failed to decode stream handle\");\n\t\treturn 4;\n\t}\n\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\tif (out_stream != NULL) {\n\t\tout_stream->id = sid;\n\t} else {\n\t\t(void)%s_stream_close(sid);\n\t}\n\treturn 0;\n}\n", cg.p, cg.p, cg.p)

	fmt.Fprintf(&body, "\n%s {\n\tc_clear_error(err);\n\tif (has_item != NULL) *has_item = false;\n\tif (out_item != NULL) memset(out_item, 0, sizeof(*out_item));\n\tif (stream == NULL || stream->id == 0) {\n\t\tc_set_literal_error(err, 3, \"invalid or closed stream handle\");\n\t\treturn 3;\n\t}\n\tuint8_t out_stack[1024];\n\tuint8_t *out_ptr = NULL;\n\tsize_t out_len = 0;\n\tuint8_t present = 0;\n\tint32_t st = %s_stream_next(stream->id, out_stack, sizeof(out_stack), &out_ptr, &out_len, &present);\n\tif (st != 0) {\n\t\tstream->id = 0;\n\t\tc_set_wire_error(err, st, out_ptr, out_len, out_stack);\n\t\treturn st;\n\t}\n\tif (present == 0u) {\n\t\tstream->id = 0;\n\t\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\t\treturn 0;\n\t}\n\tc_wire_reader_t r = { out_ptr, out_len, 0 };\n\t%s tmp;\n\tmemset(&tmp, 0, sizeof(tmp));\n\tif (!c_dec_%d(&r, &tmp) || r.off != r.len) {\n",
		nextSig, cg.p, cg.p, elemCT, ecid)
	if cNeedsFree(op.Stream.Elem) {
		fmt.Fprintf(&body, "\t\t%s(&tmp);\n", cg.cFreeFuncName(op.Stream.Elem))
	}
	if op.Stream.Elem.Kind == kindHandle {
		fmt.Fprintf(&body, "\t\tc_release_discarded_%s_handle(tmp.id, %d);\n", cg.p, op.Stream.Elem.Handle.TypeID)
	}
	fmt.Fprintf(&body, "\t\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\t\tc_set_literal_error(err, 4, \"failed to decode stream item\");\n\t\treturn 4;\n\t}\n\tif (out_ptr != NULL && out_ptr != out_stack) %s_free(out_ptr);\n\tif (has_item != NULL) *has_item = true;\n\tif (out_item != NULL) {\n\t\t*out_item = tmp;\n\t}", cg.p, cg.p)
	if op.Stream.Elem.Kind == kindHandle {
		fmt.Fprintf(&body, " else {\n\t\tc_release_discarded_%s_handle(tmp.id, %d);\n\t}", cg.p, op.Stream.Elem.Handle.TypeID)
	} else if cNeedsFree(op.Stream.Elem) {
		fmt.Fprintf(&body, " else {\n\t\t%s(&tmp);\n\t}", cg.cFreeFuncName(op.Stream.Elem))
	}
	body.WriteString("\n\treturn 0;\n}\n")

	fmt.Fprintf(&body, "\n%s {\n\tif (stream != NULL && stream->id != 0) {\n\t\t(void)%s_stream_close(stream->id);\n\t\tstream->id = 0;\n\t}\n}\n", closeSig, cg.p)
	cg.apiDefs.WriteString(body.String())
}

func (cg *cGen) renderHeader() string {
	var b strings.Builder
	guard := cg.upperP + "_BINDINGS_H"
	fmt.Fprintf(&b, "/* Code generated by logos bind. DO NOT EDIT. */\n#ifndef %s\n#define %s\n\n", guard, guard)
	b.WriteString("#include <stdbool.h>\n#include <stddef.h>\n#include <stdint.h>\n#include <string.h>\n\n")
	b.WriteString("#ifdef __cplusplus\nextern \"C\" {\n#endif\n\n")
	fmt.Fprintf(&b, "enum {\n\t%s_OK = 0,\n\t%s_ERR_GO = 1,\n\t%s_ERR_PANIC = 2,\n\t%s_ERR_HANDLE = 3,\n\t%s_ERR_WIRE = 4\n};\n\n",
		cg.upperP, cg.upperP, cg.upperP, cg.upperP, cg.upperP)
	fmt.Fprintf(&b, "typedef struct {\n\tint32_t code;\n\tchar *message;\n\tsize_t len;\n} %s_error_t;\n\n", cg.p)
	fmt.Fprintf(&b, "typedef struct {\n\tchar *data;\n\tsize_t len;\n} %s_string_t;\n\n", cg.p)
	fmt.Fprintf(&b, "typedef struct {\n\tuint8_t *data;\n\tsize_t len;\n} %s_bytes_t;\n\n", cg.p)
	fmt.Fprintf(&b, "typedef struct {\n\tuint64_t id;\n} %s_token_t;\n\n", cg.p)

	fmt.Fprintf(&b, "static inline %s_string_t %s_str(const char *s) {\n\t%s_string_t out;\n\tout.data = (char *)s;\n\tout.len = (s != NULL) ? strlen(s) : 0u;\n\treturn out;\n}\n\n",
		cg.p, cg.p, cg.p)
	fmt.Fprintf(&b, "static inline %s_bytes_t %s_bytes_view(const void *data, size_t len) {\n\t%s_bytes_t out;\n\tout.data = (uint8_t *)data;\n\tout.len = len;\n\treturn out;\n}\n\n",
		cg.p, cg.p, cg.p)

	fmt.Fprintf(&b, "void %s_error_clear(%s_error_t *err);\n", cg.p, cg.p)
	fmt.Fprintf(&b, "void %s_string_free(%s_string_t *v);\n", cg.p, cg.p)
	fmt.Fprintf(&b, "void %s_bytes_free(%s_bytes_t *v);\n", cg.p, cg.p)
	fmt.Fprintf(&b, "%s_token_t %s_cancel_new(void);\n", cg.p, cg.p)
	fmt.Fprintf(&b, "void %s_cancel_trigger(%s_token_t token);\n", cg.p, cg.p)
	fmt.Fprintf(&b, "void %s_cancel_close(%s_token_t *token);\n\n", cg.p, cg.p)

	if cg.fwdDecls.Len() > 0 {
		b.WriteString(cg.fwdDecls.String())
		b.WriteByte('\n')
	}
	if cg.typeDefs.Len() > 0 {
		b.WriteString(cg.typeDefs.String())
		b.WriteByte('\n')
	}
	if cg.freeProtos.Len() > 0 {
		b.WriteString(cg.freeProtos.String())
		b.WriteByte('\n')
	}
	b.WriteString(cg.apiProtos.String())
	b.WriteString("\n#ifdef __cplusplus\n}\n#endif\n\n#endif\n")
	return b.String()
}

func (cg *cGen) renderSource(hdrBase string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "/* Code generated by logos bind. DO NOT EDIT. */\n#include %q\n#include <stdlib.h>\n\n", hdrBase)
	b.WriteString("#if defined(__GNUC__) || defined(__clang__)\n#define LOGOS_MAYBE_UNUSED __attribute__((unused))\n#else\n#define LOGOS_MAYBE_UNUSED\n#endif\n#if defined(_WIN32)\n#define LOGOS_C_EXPORT __declspec(dllexport)\n#else\n#define LOGOS_C_EXPORT\n#endif\n#if defined(_WIN32) || (defined(__BYTE_ORDER__) && defined(__ORDER_LITTLE_ENDIAN__) && (__BYTE_ORDER__ == __ORDER_LITTLE_ENDIAN__))\n#define LOGOS_WIRE_LITTLE_ENDIAN 1\n#else\n#define LOGOS_WIRE_LITTLE_ENDIAN 0\n#endif\n\n")
	b.WriteString("#ifdef __cplusplus\nextern \"C\" {\n#endif\n")
	fmt.Fprintf(&b, "extern void %s_free(void *ptr);\n", cg.p)
	fmt.Fprintf(&b, "extern int32_t %s_handle_release(uint64_t id, int32_t expected_type, char **err_ptr, size_t *err_len);\n", cg.p)
	fmt.Fprintf(&b, "extern uint64_t %s_token_new(void);\n", cg.p)
	fmt.Fprintf(&b, "extern void %s_token_cancel(uint64_t token);\n", cg.p)
	fmt.Fprintf(&b, "extern void %s_token_close(uint64_t token);\n", cg.p)
	fmt.Fprintf(&b, "extern int32_t %s_stream_next(uint64_t stream_id, uint8_t *scratch_ptr, size_t scratch_cap, uint8_t **out_ptr, size_t *out_len, uint8_t *has_item);\n", cg.p)
	fmt.Fprintf(&b, "extern int32_t %s_stream_close(uint64_t stream_id);\n", cg.p)
	fmt.Fprintf(&b, "extern int32_t %s_call(int32_t op, uint64_t token, const uint8_t *in_ptr, size_t in_len, uint8_t *scratch_ptr, size_t scratch_cap, uint8_t **out_ptr, size_t *out_len);\n", cg.p)
	fmt.Fprintf(&b, "\nLOGOS_MAYBE_UNUSED static void c_release_discarded_%s_handle(uint64_t id, int32_t expected_type) {\n\tif (id != 0u) {\n\t\t(void)%s_handle_release(id, expected_type, NULL, NULL);\n\t}\n}\n", cg.p, cg.p)
	b.WriteString(cg.extProtos.String())
	b.WriteString("#ifdef __cplusplus\n}\n#endif\n")

	const cWireHelpers = `
typedef struct {
	uint8_t *data;
	size_t len;
	size_t cap;
	uint8_t *stack;
} c_wire_writer_t;

typedef struct {
	const uint8_t *data;
	size_t len;
	size_t off;
} c_wire_reader_t;

LOGOS_MAYBE_UNUSED static void c_w_init(c_wire_writer_t *w, uint8_t *stack, size_t cap) {
	w->data = stack;
	w->len = 0;
	w->cap = cap;
	w->stack = stack;
}

LOGOS_MAYBE_UNUSED static void c_w_free(c_wire_writer_t *w) {
	if (w->data != NULL && w->data != w->stack) {
		free(w->data);
	}
	w->data = NULL;
	w->len = 0;
	w->cap = 0;
}

LOGOS_MAYBE_UNUSED static bool c_w_reserve(c_wire_writer_t *w, size_t extra) {
	if (extra > ((size_t)-1) - w->len) return false;
	size_t need = w->len + extra;
	if (need <= w->cap) return true;
	size_t next = w->cap > 0 ? w->cap : 256u;
	while (next < need) {
		if (next > ((size_t)-1) / 2u) {
			next = need;
			break;
		}
		next *= 2u;
	}
	uint8_t *buf = NULL;
	if (w->data == w->stack) {
		buf = (uint8_t *)malloc(next);
		if (buf == NULL) return false;
		if (w->len > 0u) memcpy(buf, w->stack, w->len);
	} else {
		buf = (uint8_t *)realloc(w->data, next);
		if (buf == NULL) return false;
	}
	w->data = buf;
	w->cap = next;
	return true;
}

LOGOS_MAYBE_UNUSED static bool c_w_bytes(c_wire_writer_t *w, const uint8_t *src, size_t n) {
	if (n == 0u) return true;
	if (src == NULL || !c_w_reserve(w, n)) return false;
	memcpy(w->data + w->len, src, n);
	w->len += n;
	return true;
}

LOGOS_MAYBE_UNUSED static bool c_w_u8(c_wire_writer_t *w, uint8_t v) {
	return c_w_bytes(w, &v, 1u);
}

LOGOS_MAYBE_UNUSED static bool c_w_u16(c_wire_writer_t *w, uint16_t v) {
	uint8_t b[2] = { (uint8_t)(v & 0xffu), (uint8_t)((v >> 8) & 0xffu) };
	return c_w_bytes(w, b, 2u);
}

LOGOS_MAYBE_UNUSED static bool c_w_u32(c_wire_writer_t *w, uint32_t v) {
	uint8_t b[4] = {
		(uint8_t)(v & 0xffu),
		(uint8_t)((v >> 8) & 0xffu),
		(uint8_t)((v >> 16) & 0xffu),
		(uint8_t)((v >> 24) & 0xffu)
	};
	return c_w_bytes(w, b, 4u);
}

LOGOS_MAYBE_UNUSED static bool c_w_u64(c_wire_writer_t *w, uint64_t v) {
	uint8_t b[8] = {
		(uint8_t)(v & 0xffu),
		(uint8_t)((v >> 8) & 0xffu),
		(uint8_t)((v >> 16) & 0xffu),
		(uint8_t)((v >> 24) & 0xffu),
		(uint8_t)((v >> 32) & 0xffu),
		(uint8_t)((v >> 40) & 0xffu),
		(uint8_t)((v >> 48) & 0xffu),
		(uint8_t)((v >> 56) & 0xffu)
	};
	return c_w_bytes(w, b, 8u);
}

LOGOS_MAYBE_UNUSED static bool c_r_u8(c_wire_reader_t *r, uint8_t *out) {
	if ((r->len - r->off) < 1u) return false;
	*out = r->data[r->off++];
	return true;
}

LOGOS_MAYBE_UNUSED static bool c_r_u16(c_wire_reader_t *r, uint16_t *out) {
	if ((r->len - r->off) < 2u) return false;
	const uint8_t *p = r->data + r->off;
	*out = (uint16_t)p[0] | ((uint16_t)p[1] << 8);
	r->off += 2u;
	return true;
}

LOGOS_MAYBE_UNUSED static bool c_r_u32(c_wire_reader_t *r, uint32_t *out) {
	if ((r->len - r->off) < 4u) return false;
	const uint8_t *p = r->data + r->off;
	*out = (uint32_t)p[0] | ((uint32_t)p[1] << 8) | ((uint32_t)p[2] << 16) | ((uint32_t)p[3] << 24);
	r->off += 4u;
	return true;
}

LOGOS_MAYBE_UNUSED static bool c_r_u64(c_wire_reader_t *r, uint64_t *out) {
	if ((r->len - r->off) < 8u) return false;
	const uint8_t *p = r->data + r->off;
	*out = (uint64_t)p[0] | ((uint64_t)p[1] << 8) | ((uint64_t)p[2] << 16) | ((uint64_t)p[3] << 24) |
		((uint64_t)p[4] << 32) | ((uint64_t)p[5] << 40) | ((uint64_t)p[6] << 48) | ((uint64_t)p[7] << 56);
	r->off += 8u;
	return true;
}

static void c_clear_error(__CPREFIX___error_t *err) {
	if (err == NULL) return;
	if (err->message != NULL) {
		free(err->message);
		err->message = NULL;
	}
	err->code = 0;
	err->len = 0;
}

LOGOS_MAYBE_UNUSED static void c_set_literal_error(__CPREFIX___error_t *err, int32_t code, const char *lit) {
	if (err == NULL) return;
	c_clear_error(err);
	err->code = code;
	size_t n = (lit != NULL) ? strlen(lit) : 0u;
	char *copy = (char *)malloc(n + 1u);
	if (copy != NULL) {
		if (n > 0u) memcpy(copy, lit, n);
		copy[n] = '\0';
		err->message = copy;
		err->len = n;
	}
}

LOGOS_MAYBE_UNUSED static void c_set_owned_error(__CPREFIX___error_t *err, int32_t code, char *go_msg, size_t n) {
	if (err == NULL) {
		if (go_msg != NULL) __CPREFIX___free(go_msg);
		return;
	}
	c_clear_error(err);
	err->code = code;
	char *copy = (char *)malloc(n + 1u);
	if (copy != NULL) {
		if (n > 0u && go_msg != NULL) memcpy(copy, go_msg, n);
		copy[n] = '\0';
		err->message = copy;
		err->len = n;
	}
	if (go_msg != NULL) __CPREFIX___free(go_msg);
}

LOGOS_MAYBE_UNUSED static void c_set_wire_error(__CPREFIX___error_t *err, int32_t code, uint8_t *ptr, size_t n, uint8_t *stack) {
	if (err != NULL) {
		c_clear_error(err);
		err->code = code;
		char *copy = (char *)malloc(n + 1u);
		if (copy != NULL) {
			if (n > 0u && ptr != NULL) memcpy(copy, ptr, n);
			copy[n] = '\0';
			err->message = copy;
			err->len = n;
		}
	}
	if (ptr != NULL && ptr != stack) __CPREFIX___free(ptr);
}

void __CPREFIX___error_clear(__CPREFIX___error_t *err) {
	c_clear_error(err);
}

void __CPREFIX___string_free(__CPREFIX___string_t *v) {
	if (v == NULL) return;
	free(v->data);
	v->data = NULL;
	v->len = 0;
}

void __CPREFIX___bytes_free(__CPREFIX___bytes_t *v) {
	if (v == NULL) return;
	free(v->data);
	v->data = NULL;
	v->len = 0;
}

__CPREFIX___token_t __CPREFIX___cancel_new(void) {
	__CPREFIX___token_t t;
	t.id = __CPREFIX___token_new();
	return t;
}

void __CPREFIX___cancel_trigger(__CPREFIX___token_t token) {
	if (token.id != 0u) __CPREFIX___token_cancel(token.id);
}

void __CPREFIX___cancel_close(__CPREFIX___token_t *token) {
	if (token != NULL && token->id != 0u) {
		__CPREFIX___token_close(token->id);
		token->id = 0u;
	}
}
`
	b.WriteString(strings.ReplaceAll(cWireHelpers, "__CPREFIX__", cg.p))
	b.WriteString(cg.freeDefs.String())
	if cg.codecProt.Len() > 0 {
		b.WriteByte('\n')
		b.WriteString(cg.codecProt.String())
		b.WriteString(cg.codecDefs.String())
	}
	b.WriteString(cg.apiDefs.String())
	return exportCCompanionDefinitions(cg.renderHeader(), b.String())
}

func (cg *cGen) renderPkgConfig() string {
	return fmt.Sprintf(`prefix=${pcfiledir}/..
includedir=${prefix}/include
libdir=${prefix}/lib

Name: %s
Description: LoGOs C bindings for %s
Version: 0.1.0
Cflags: -I${includedir}
Libs: -L${libdir} -l%s
`, cg.p, cg.s.ImportPath, cg.s.Library)
}

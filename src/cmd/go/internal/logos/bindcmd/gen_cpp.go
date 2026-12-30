// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
)

type cppArtifacts struct {
	HeaderName  string
	CHeaderName string
	CSourceName string
	PkgCfgName  string
	Header      []byte
	CHeader     []byte
	CSource     []byte
	PkgConfig   []byte
}

type cppGen struct {
	s          *nativeSchema
	p          string
	ns         string
	codecIDs   map[string]int
	emittedDef map[string]bool
	fwdDecls   strings.Builder
	typeDefs   strings.Builder
	extProtos  strings.Builder
	codecProt  strings.Builder
	codecDefs  strings.Builder
	handleDecl strings.Builder
	handleDefs strings.Builder
	funcDefs   strings.Builder
	usedTypes  map[string]bool
	goos       string
}

var cppReservedWords = map[string]bool{
	"alignas": true, "alignof": true, "and": true, "and_eq": true, "asm": true,
	"atomic_cancel": true, "atomic_commit": true, "atomic_noexcept": true, "auto": true,
	"bitand": true, "bitor": true, "bool": true, "break": true, "case": true,
	"catch": true, "char": true, "char8_t": true, "char16_t": true, "char32_t": true,
	"class": true, "compl": true, "concept": true, "const": true, "consteval": true,
	"constexpr": true, "constinit": true, "const_cast": true, "continue": true,
	"co_await": true, "co_return": true, "co_yield": true, "decltype": true,
	"default": true, "delete": true, "do": true, "double": true, "dynamic_cast": true,
	"else": true, "enum": true, "errno": true, "explicit": true, "export": true,
	"extern": true, "false": true, "final": true, "float": true, "for": true,
	"friend": true, "goto": true, "if": true, "inline": true, "int": true, "long": true,
	"module": true, "mutable": true, "namespace": true, "new": true, "noexcept": true,
	"not": true, "not_eq": true, "nullptr": true, "operator": true, "or": true,
	"or_eq": true, "override": true, "private": true, "protected": true, "public": true,
	"reflexpr": true, "register": true, "reinterpret_cast": true, "requires": true,
	"return": true, "short": true, "signed": true, "sizeof": true, "static": true,
	"static_assert": true, "static_cast": true, "struct": true, "switch": true,
	"synchronized": true, "template": true, "this": true, "thread_local": true,
	"throw": true, "true": true, "try": true, "typedef": true, "typeid": true,
	"typename": true, "union": true, "unsigned": true, "using": true, "virtual": true,
	"void": true, "volatile": true, "wchar_t": true, "while": true, "xor": true,
	"xor_eq": true, "std": true, "logos": true, "detail": true, "ffi": true,
}

func cppIdent(raw string) string {
	id := snakeIdent(raw)
	if cppReservedWords[id] {
		return id + "_"
	}
	return id
}

func cppTypeIdent(raw string) string {
	id := sanitizeCIdent(raw)
	if cppReservedWords[id] {
		return id + "_"
	}
	return id
}

func uniqueCppIdents(names []string, reserved map[string]bool) []string {
	used := map[string]int{}
	out := make([]string, len(names))
	for i, raw := range names {
		id := cppIdent(raw)
		if reserved != nil && reserved[id] {
			id += "_fn"
		}
		used[id]++
		if used[id] > 1 {
			id = fmt.Sprintf("%s_%d", id, used[id])
		}
		out[i] = id
	}
	return out
}

func generateCppBindings(s *nativeSchema) *cppArtifacts {
	return generateCppBindingsForTarget(s, runtime.GOOS)
}

func generateCppBindingsForTarget(s *nativeSchema, goos string) *cppArtifacts {
	cArt := generateCBindings(s)
	ns := cppIdent(s.PkgName)
	if s.HasCustomPrefix {
		ns = cppIdent(s.CPrefix)
	}
	g := &cppGen{
		s:          s,
		p:          s.CPrefix,
		ns:         ns,
		codecIDs:   map[string]int{},
		emittedDef: map[string]bool{},
		usedTypes:  map[string]bool{},
		goos:       goos,
	}
	for _, sd := range s.Structs {
		tName := cppTypeIdent(sd.Name)
		g.usedTypes[tName] = true
		fmt.Fprintf(&g.fwdDecls, "struct %s;\n", tName)
	}
	for _, ud := range s.Unions {
		g.usedTypes[cppTypeIdent(ud.Name)] = true
	}
	for _, hd := range s.Handles {
		tName := cppTypeIdent(hd.Name)
		g.usedTypes[tName] = true
		fmt.Fprintf(&g.fwdDecls, "class %s;\n", tName)
	}

	// Emit value structs and closed unions in topological non-boxed dependency order.
	for _, sd := range s.Structs {
		if bt := s.typeByKey["struct:"+sd.Named.String()]; bt != nil {
			g.emitValueDef(bt)
		}
	}
	for _, ud := range s.Unions {
		if bt := s.typeByKey["union:"+ud.Named.String()]; bt != nil {
			g.emitValueDef(bt)
		}
	}

	// Emit RAII Handle class declarations first, then out-of-line method implementations
	// so handle methods taking/returning other handles compile regardless of declaration order.
	for _, hd := range s.Handles {
		g.emitHandleClass(hd)
	}

	// Emit top-level functions.
	g.emitTopLevelFuncs()

	hdrName := s.CPrefix + ".hpp"
	pcName := s.CPrefix + "-cpp.pc"
	return &cppArtifacts{
		HeaderName:  hdrName,
		CHeaderName: cArt.HeaderName,
		CSourceName: cArt.SourceName,
		PkgCfgName:  pcName,
		Header:      []byte(g.renderHeader()),
		CHeader:     cArt.Header,
		CSource:     cArt.Source,
		PkgConfig:   []byte(g.renderPkgConfig()),
	}
}

func validateCppSchema(s *nativeSchema) error {
	nodes := map[string]*bindType{}
	var order []string
	add := func(t *bindType) {
		if t == nil || nodes[t.Key] != nil {
			return
		}
		nodes[t.Key] = t
		order = append(order, t.Key)
	}
	for _, sd := range s.Structs {
		add(s.typeByKey["struct:"+sd.Named.String()])
	}
	for _, ud := range s.Unions {
		add(s.typeByKey["union:"+ud.Named.String()])
	}
	edges := map[string][]string{}
	for key, t := range nodes {
		deps := map[string]bool{}
		var collect func(*bindType)
		collect = func(ft *bindType) {
			if ft == nil {
				return
			}
			switch ft.Kind {
			case kindOption, kindNonNilPtr, kindArray:
				collect(ft.Elem)
			case kindSlice:
				switch ft.Elem.Kind {
				case kindUnion, kindOption, kindArray, kindSlice, kindMap:
					collect(ft.Elem)
				}
			case kindMap:
				collect(ft.MapKey)
				switch ft.Elem.Kind {
				case kindUnion, kindOption, kindArray, kindSlice, kindMap:
					collect(ft.Elem)
				}
			case kindStruct, kindUnion:
				deps[ft.Key] = true
			}
		}
		var collectBoxedUnions func(*bindType)
		collectBoxedUnions = func(ft *bindType) {
			if ft == nil {
				return
			}
			switch ft.Kind {
			case kindUnion:
				deps[ft.Key] = true
			case kindOption, kindNonNilPtr, kindArray, kindSlice:
				collectBoxedUnions(ft.Elem)
			case kindMap:
				collectBoxedUnions(ft.MapKey)
				collectBoxedUnions(ft.Elem)
			case kindStruct:
				// Struct boundary stops descent.
			}
		}
		switch t.Kind {
		case kindStruct:
			for _, f := range t.Struct.Fields {
				if f.Boxed {
					collectBoxedUnions(f.Type)
					continue
				}
				collect(f.Type)
			}
		case kindUnion:
			for _, v := range t.Union.Variants {
				if !v.Boxed {
					collect(v.Type)
				} else {
					collectBoxedUnions(v.Type)
				}
			}
		}
		for dep := range deps {
			edges[key] = append(edges[key], dep)
		}
		slices.Sort(edges[key])
	}
	const (
		white = 0
		grey  = 1
		black = 2
	)
	state := map[string]int{}
	var stack []string
	var visit func(key string) []string
	visit = func(key string) []string {
		state[key] = grey
		stack = append(stack, key)
		defer func() { stack = stack[:len(stack)-1] }()
		for _, dep := range edges[key] {
			switch state[dep] {
			case grey:
				idx := slices.Index(stack, dep)
				return slices.Clone(stack[idx:])
			case white:
				if _, ok := nodes[dep]; !ok {
					continue
				}
				if cycle := visit(dep); cycle != nil {
					return cycle
				}
			}
		}
		state[key] = black
		return nil
	}
	for _, key := range order {
		if state[key] != white {
			continue
		}
		cycle := visit(key)
		if cycle == nil {
			continue
		}
		for _, ck := range cycle {
			if node := nodes[ck]; node != nil && node.Kind == kindUnion && node.Union != nil {
				return fmt.Errorf("recursive closed union %s cannot be bound to C++", node.Union.Name)
			}
		}
		name := ""
		if first := nodes[cycle[0]]; first != nil {
			if first.Struct != nil {
				name = first.Struct.Name
			} else if first.Union != nil {
				name = first.Union.Name
			}
		}
		return fmt.Errorf("recursive closed union %s cannot be bound to C++", name)
	}
	return nil
}

func (g *cppGen) unionNeedsWrappers(ud *unionDef) bool {
	seen := map[string]bool{}
	for _, v := range ud.Variants {
		vt := g.cppValueType(v.Type)
		if v.Boxed {
			vt = "::logos::ffi::Box<" + vt + ">"
		}
		if seen[vt] {
			return true
		}
		seen[vt] = true
	}
	return false
}

func (g *cppGen) emitValueDef(t *bindType) {
	if t == nil {
		return
	}
	switch t.Kind {
	case kindNonNilPtr, kindOption, kindArray:
		g.emitValueDef(t.Elem)
		return
	case kindSlice, kindMap:
		// std::vector and std::map tolerate incomplete struct elements,
		// while closed union `using U = std::variant<...>` aliases must be declared before use.
		if t.Kind == kindMap {
			g.emitValueDef(t.MapKey)
		}
		if t.Elem.Kind == kindUnion || t.Elem.Kind == kindOption || t.Elem.Kind == kindArray || t.Elem.Kind == kindSlice || t.Elem.Kind == kindMap {
			g.emitValueDef(t.Elem)
		}
		return
	}
	if t.Kind != kindStruct && t.Kind != kindUnion {
		return
	}
	if g.emittedDef[t.Key] {
		return
	}
	// Mark before walking non-boxed edges; recursive cycles are already broken by Boxed=true.
	switch t.Kind {
	case kindStruct:
		for _, f := range t.Struct.Fields {
			if !f.Boxed {
				g.emitValueDef(f.Type)
			} else {
				inner := f.Type
				if inner.Kind == kindOption {
					inner = inner.Elem
				}
				if inner.Kind == kindUnion {
					g.emitValueDef(inner)
				}
			}
		}
		if g.emittedDef[t.Key] {
			return
		}
		g.emittedDef[t.Key] = true
		stName := cppTypeIdent(t.Struct.Name)
		rawNames := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawNames[i] = f.Name
		}
		fNames := uniqueCppIdents(rawNames, nil)
		fmt.Fprintf(&g.typeDefs, "struct %s {\n", stName)
		for i, f := range t.Struct.Fields {
			if f.Boxed {
				inner := f.Type
				if inner.Kind == kindOption {
					inner = inner.Elem
				}
				fmt.Fprintf(&g.typeDefs, "\t::logos::ffi::Box<%s> %s{};\n", g.cppValueType(inner), fNames[i])
			} else {
				fmt.Fprintf(&g.typeDefs, "\t%s %s{};\n", g.cppValueType(f.Type), fNames[i])
			}
		}
		g.typeDefs.WriteString("};\n\n")

		for _, f := range t.Struct.Fields {
			if f.Boxed {
				if f.Type.Kind == kindOption {
					g.emitValueDef(f.Type.Elem)
				} else {
					g.emitValueDef(f.Type)
				}
			} else if f.Type.Kind == kindSlice || f.Type.Kind == kindMap {
				g.emitValueDef(f.Type.Elem)
			}
		}

	case kindUnion:
		for _, v := range t.Union.Variants {
			if !v.Boxed {
				g.emitValueDef(v.Type)
			}
		}
		if g.emittedDef[t.Key] {
			return
		}
		g.emittedDef[t.Key] = true
		uName := cppTypeIdent(t.Union.Name)
		wrap := g.unionNeedsWrappers(t.Union)
		var alts []string
		for _, v := range t.Union.Variants {
			vt := g.cppValueType(v.Type)
			if v.Boxed {
				vt = "::logos::ffi::Box<" + vt + ">"
			}
			if wrap {
				wName := fmt.Sprintf("%s_%s", uName, sanitizeCIdent(v.Name))
				fmt.Fprintf(&g.typeDefs, "struct %s {\n\t%s value{};\n};\n", wName, vt)
				alts = append(alts, wName)
			} else {
				alts = append(alts, vt)
			}
		}
		fmt.Fprintf(&g.typeDefs, "using %s = std::variant<%s>;\n\n", uName, strings.Join(alts, ", "))
		for _, v := range t.Union.Variants {
			if v.Boxed {
				g.emitValueDef(v.Type)
			}
		}
	}
}

func (g *cppGen) cppValueType(t *bindType) string {
	switch t.Kind {
	case kindBool:
		return "bool"
	case kindInt8:
		return "int8_t"
	case kindInt16:
		return "int16_t"
	case kindInt32:
		return "int32_t"
	case kindInt64, kindInt:
		return "int64_t"
	case kindUint8:
		return "uint8_t"
	case kindUint16:
		return "uint16_t"
	case kindUint32:
		return "uint32_t"
	case kindUint64, kindUint:
		return "uint64_t"
	case kindFloat32:
		return "float"
	case kindFloat64:
		return "double"
	case kindString:
		return "std::string"
	case kindBytes:
		return "std::vector<uint8_t>"
	case kindNonNilPtr:
		return g.cppValueType(t.Elem)
	case kindStruct:
		return cppTypeIdent(t.Struct.Name)
	case kindUnion:
		return cppTypeIdent(t.Union.Name)
	case kindHandle:
		hName := cppTypeIdent(t.Handle.Name)
		if t.Nullable {
			return "std::optional<" + hName + ">"
		}
		return hName
	case kindSlice:
		return "std::vector<" + g.cppValueType(t.Elem) + ">"
	case kindArray:
		return fmt.Sprintf("std::array<%s, %d>", g.cppValueType(t.Elem), t.ArrayLen)
	case kindMap:
		return fmt.Sprintf("std::map<%s, %s>", g.cppValueType(t.MapKey), g.cppValueType(t.Elem))
	case kindOption:
		return "std::optional<" + g.cppValueType(t.Elem) + ">"
	}
	return "uint64_t"
}

func (g *cppGen) cppParamType(t *bindType) string {
	switch t.Kind {
	case kindBool, kindInt8, kindInt16, kindInt32, kindInt64, kindInt,
		kindUint8, kindUint16, kindUint32, kindUint64, kindUint,
		kindFloat32, kindFloat64:
		return g.cppValueType(t)
	case kindString:
		return "std::string_view"
	case kindBytes:
		return "std::span<const uint8_t>"
	case kindHandle:
		hName := cppTypeIdent(t.Handle.Name)
		if t.Nullable {
			return "const " + hName + "*"
		}
		return "const " + hName + "&"
	default:
		return "const " + g.cppValueType(t) + "&"
	}
}

func (g *cppGen) cppReturnType(op *bindFunc) string {
	if op.Stream != nil {
		return fmt.Sprintf("::logos::ffi::Stream<%s, detail::StreamOps>", g.cppValueType(op.Stream.Elem))
	}
	switch len(op.Results) {
	case 0:
		return "void"
	case 1:
		return g.cppValueType(op.Results[0])
	default:
		parts := make([]string, len(op.Results))
		for i, rt := range op.Results {
			parts[i] = g.cppValueType(rt)
		}
		return "std::tuple<" + strings.Join(parts, ", ") + ">"
	}
}

func (g *cppGen) fastABICppType(t *bindType) string {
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

func (g *cppGen) ensureCppCodec(t *bindType) int {
	if t.Kind == kindNonNilPtr {
		return g.ensureCppCodec(t.Elem)
	}
	if id, ok := g.codecIDs[t.Key]; ok {
		return id
	}
	id := len(g.codecIDs)
	g.codecIDs[t.Key] = id
	valT := g.cppValueType(t)

	encParamT := "const " + valT + "&"
	switch t.Kind {
	case kindString:
		encParamT = "std::string_view"
	case kindBytes:
		encParamT = "std::span<const uint8_t>"
	case kindHandle:
		encParamT = "uint64_t"
	}

	fmt.Fprintf(&g.codecProt, "inline bool enc_%d(::logos::ffi::WireWriter& w, %s v);\n", id, encParamT)
	fmt.Fprintf(&g.codecProt, "inline bool dec_%d(::logos::ffi::WireReader& r, %s& out);\n", id, valT)

	encBody, decBody := g.cppCodecBodies(t)
	fmt.Fprintf(&g.codecDefs, "\ninline bool enc_%d(::logos::ffi::WireWriter& w, %s v) {\n%s\n}\n", id, encParamT, encBody)
	fmt.Fprintf(&g.codecDefs, "\ninline bool dec_%d(::logos::ffi::WireReader& r, %s& out) {\n%s\n}\n", id, valT, decBody)
	return id
}

func (g *cppGen) emitEncArgExpr(t *bindType, cid int, expr string) string {
	if t.Kind == kindHandle {
		if t.Nullable {
			return fmt.Sprintf("detail::enc_%d(w, (%s != nullptr) ? %s->raw_id() : 0u)", cid, expr, expr)
		}
		return fmt.Sprintf("detail::enc_%d(w, %s.raw_id())", cid, expr)
	}
	return fmt.Sprintf("detail::enc_%d(w, %s)", cid, expr)
}

func (g *cppGen) emitEncValueExpr(t *bindType, cid int, expr string) string {
	if t.Kind == kindHandle {
		if t.Nullable {
			return fmt.Sprintf("enc_%d(w, %s.has_value() ? %s->raw_id() : 0u)", cid, expr, expr)
		}
		return fmt.Sprintf("enc_%d(w, %s.raw_id())", cid, expr)
	}
	return fmt.Sprintf("enc_%d(w, %s)", cid, expr)
}

func (g *cppGen) cppCodecBodies(t *bindType) (string, string) {
	valT := g.cppValueType(t)
	switch t.Kind {
	case kindBool:
		return "\treturn w.u8(v ? 1u : 0u);",
			"\tuint8_t b = 0;\n\tif (!r.u8(b) || b > 1u) return false;\n\tout = (b != 0u);\n\treturn true;"
	case kindInt8, kindUint8:
		return "\treturn w.u8(static_cast<uint8_t>(v));",
			fmt.Sprintf("\tuint8_t b = 0;\n\tif (!r.u8(b)) return false;\n\tout = static_cast<%s>(b);\n\treturn true;", valT)
	case kindInt16, kindUint16:
		return "\treturn w.u16(static_cast<uint16_t>(v));",
			fmt.Sprintf("\tuint16_t x = 0;\n\tif (!r.u16(x)) return false;\n\tout = static_cast<%s>(x);\n\treturn true;", valT)
	case kindInt32, kindUint32:
		return "\treturn w.u32(static_cast<uint32_t>(v));",
			fmt.Sprintf("\tuint32_t x = 0;\n\tif (!r.u32(x)) return false;\n\tout = static_cast<%s>(x);\n\treturn true;", valT)
	case kindInt64, kindInt, kindUint64, kindUint:
		return "\treturn w.u64(static_cast<uint64_t>(v));",
			fmt.Sprintf("\tuint64_t x = 0;\n\tif (!r.u64(x)) return false;\n\tout = static_cast<%s>(x);\n\treturn true;", valT)
	case kindFloat32:
		return "\tuint32_t bits = 0;\n\tstd::memcpy(&bits, &v, 4);\n\treturn w.u32(bits);",
			"\tuint32_t bits = 0;\n\tif (!r.u32(bits)) return false;\n\tstd::memcpy(&out, &bits, 4);\n\treturn true;"
	case kindFloat64:
		return "\tuint64_t bits = 0;\n\tstd::memcpy(&bits, &v, 8);\n\treturn w.u64(bits);",
			"\tuint64_t bits = 0;\n\tif (!r.u64(bits)) return false;\n\tstd::memcpy(&out, &bits, 8);\n\treturn true;"
	case kindHandle:
		hName := cppTypeIdent(t.Handle.Name)
		if t.Nullable {
			dec := fmt.Sprintf("\tuint64_t id = 0;\n\tif (!r.u64(id)) return false;\n\tif (id == 0u) {\n\t\tout.reset();\n\t} else {\n\t\tout.emplace(%s(id));\n\t}\n\treturn true;", hName)
			return "\treturn w.u64(v);", dec
		}
		dec := fmt.Sprintf("\tuint64_t id = 0;\n\tif (!r.u64(id) || id == 0u) return false;\n\tout = %s(id);\n\treturn true;", hName)
		return "\treturn v != 0u && w.u64(v);", dec
	case kindString:
		enc := "\tif (v.size() > 0x7fffffffu) return false;\n\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\treturn w.bytes(reinterpret_cast<const uint8_t*>(v.data()), v.size());"
		dec := "\tuint32_t n = 0;\n\tif (!r.u32(n) || static_cast<size_t>(n) > r.remaining()) return false;\n\tout.assign(reinterpret_cast<const char*>(r.take(static_cast<size_t>(n))), static_cast<size_t>(n));\n\treturn true;"
		return enc, dec
	case kindBytes:
		enc := "\tif (v.size() > 0x7fffffffu) return false;\n\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\treturn w.bytes(v.data(), v.size());"
		dec := "\tuint32_t n = 0;\n\tif (!r.u32(n) || static_cast<size_t>(n) > r.remaining()) return false;\n\tconst uint8_t* p = r.take(static_cast<size_t>(n));\n\tout.assign(p, p + static_cast<size_t>(n));\n\treturn true;"
		return enc, dec
	case kindSlice:
		eid := g.ensureCppCodec(t.Elem)
		elemT := g.cppValueType(t.Elem)
		if enc, dec, ok := g.emitCppFixedSliceCodec(t.Elem, elemT, eid); ok {
			return enc, dec
		}
		enc := fmt.Sprintf("\tif (v.size() > 0x7fffffffu) return false;\n\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\tfor (const auto& item : v) {\n\t\tif (!%s) return false;\n\t}\n\treturn true;",
			g.emitEncValueExpr(t.Elem, eid, "item"))
		countGuard := "n > 1048576u"
		if mw := minWireSize(t.Elem); mw == 1 {
			countGuard = "static_cast<size_t>(n) > r.remaining()"
		} else if mw > 1 {
			countGuard = fmt.Sprintf("static_cast<size_t>(n) > r.remaining() / %du", mw)
		}
		dec := fmt.Sprintf("\tuint32_t n = 0;\n\tif (!r.u32(n)) return false;\n\tout.clear();\n\tif (n == 0u) return true;\n\tif (%s) return false;\n\tout.reserve(static_cast<size_t>(n));\n\tfor (uint32_t i = 0; i < n; ++i) {\n\t\t%s item{};\n\t\tif (!dec_%d(r, item)) return false;\n\t\tout.push_back(std::move(item));\n\t}\n\treturn true;",
			countGuard, elemT, eid)
		return enc, dec
	case kindArray:
		if t.Elem.Kind == kindUint8 {
			enc := fmt.Sprintf("\treturn w.bytes(v.data(), %du);", t.ArrayLen)
			dec := fmt.Sprintf("\tif (r.remaining() < %du) return false;\n\tstd::memcpy(out.data(), r.take(%du), %du);\n\treturn true;", t.ArrayLen, t.ArrayLen, t.ArrayLen)
			return enc, dec
		}
		eid := g.ensureCppCodec(t.Elem)
		enc := fmt.Sprintf("\tfor (size_t i = 0; i < %du; ++i) {\n\t\tif (!%s) return false;\n\t}\n\treturn true;",
			t.ArrayLen, g.emitEncValueExpr(t.Elem, eid, "v[i]"))
		dec := fmt.Sprintf("\tfor (size_t i = 0; i < %du; ++i) {\n\t\tif (!dec_%d(r, out[i])) return false;\n\t}\n\treturn true;",
			t.ArrayLen, eid)
		return enc, dec
	case kindMap:
		kid := g.ensureCppCodec(t.MapKey)
		vid := g.ensureCppCodec(t.Elem)
		kT := g.cppValueType(t.MapKey)
		vT := g.cppValueType(t.Elem)
		enc := fmt.Sprintf("\tif (v.size() > 0x7fffffffu) return false;\n\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\tfor (const auto& kv : v) {\n\t\tif (!%s) return false;\n\t\tif (!%s) return false;\n\t}\n\treturn true;",
			g.emitEncValueExpr(t.MapKey, kid, "kv.first"),
			g.emitEncValueExpr(t.Elem, vid, "kv.second"))
		mapGuard := "n > 1048576u"
		if mw := minWireSize(t.MapKey) + minWireSize(t.Elem); mw == 1 {
			mapGuard = "static_cast<size_t>(n) > r.remaining()"
		} else if mw > 1 {
			mapGuard = fmt.Sprintf("static_cast<size_t>(n) > r.remaining() / %du", mw)
		}
		dec := fmt.Sprintf("\tuint32_t n = 0;\n\tif (!r.u32(n)) return false;\n\tout.clear();\n\tif (n == 0u) return true;\n\tif (%s) return false;\n\tfor (uint32_t i = 0; i < n; ++i) {\n\t\t%s k{};\n\t\t%s val{};\n\t\tif (!dec_%d(r, k) || !dec_%d(r, val)) return false;\n\t\tout.insert_or_assign(std::move(k), std::move(val));\n\t}\n\treturn true;",
			mapGuard, kT, vT, kid, vid)
		return enc, dec
	case kindOption:
		eid := g.ensureCppCodec(t.Elem)
		elemT := g.cppValueType(t.Elem)
		enc := fmt.Sprintf("\tif (!v.has_value()) return w.u8(0u);\n\tif (!w.u8(1u)) return false;\n\treturn %s;",
			g.emitEncValueExpr(t.Elem, eid, "*v"))
		dec := fmt.Sprintf("\tuint8_t b = 0;\n\tif (!r.u8(b) || b > 1u) return false;\n\tif (b == 0u) {\n\t\tout.reset();\n\t\treturn true;\n\t}\n\t%s inner{};\n\tif (!dec_%d(r, inner)) return false;\n\tout = std::move(inner);\n\treturn true;",
			elemT, eid)
		return enc, dec
	case kindStruct:
		if len(t.Struct.Fields) == 0 {
			return "\t(void)w;\n\t(void)v;\n\treturn true;", "\t(void)r;\n\tout = {};\n\treturn true;"
		}
		rawNames := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawNames[i] = f.Name
		}
		fNames := uniqueCppIdents(rawNames, nil)
		var enc, dec strings.Builder
		dec.WriteString("\tout = {};\n")
		for i, f := range t.Struct.Fields {
			fn := fNames[i]
			if f.Boxed && f.Type.Kind == kindOption {
				inner := f.Type.Elem
				iid := g.ensureCppCodec(inner)
				innerT := g.cppValueType(inner)
				fmt.Fprintf(&enc, "\tif (!v.%s) {\n\t\tif (!w.u8(0u)) return false;\n\t} else {\n\t\tif (!w.u8(1u) || !%s) return false;\n\t}\n",
					fn, g.emitEncValueExpr(inner, iid, "(*v."+fn+")"))
				fmt.Fprintf(&dec, "\t{\n\t\tuint8_t b = 0;\n\t\tif (!r.u8(b) || b > 1u) return false;\n\t\tif (b == 1u) {\n\t\t\t%s box_val{};\n\t\t\tif (!dec_%d(r, box_val)) return false;\n\t\t\tout.%s = ::logos::ffi::make_box<%s>(std::move(box_val));\n\t\t}\n\t}\n",
					innerT, iid, fn, innerT)
			} else if f.Boxed {
				iid := g.ensureCppCodec(f.Type)
				innerT := g.cppValueType(f.Type)
				fmt.Fprintf(&enc, "\tif (!v.%s || !%s) return false;\n",
					fn, g.emitEncValueExpr(f.Type, iid, "(*v."+fn+")"))
				fmt.Fprintf(&dec, "\t{\n\t\t%s box_val{};\n\t\tif (!dec_%d(r, box_val)) return false;\n\t\tout.%s = ::logos::ffi::make_box<%s>(std::move(box_val));\n\t}\n",
					innerT, iid, fn, innerT)
			} else {
				fid := g.ensureCppCodec(f.Type)
				fmt.Fprintf(&enc, "\tif (!%s) return false;\n", g.emitEncValueExpr(f.Type, fid, "v."+fn))
				fmt.Fprintf(&dec, "\tif (!dec_%d(r, out.%s)) return false;\n", fid, fn)
			}
		}
		enc.WriteString("\treturn true;")
		dec.WriteString("\treturn true;")
		return enc.String(), dec.String()
	case kindUnion:
		uName := cppTypeIdent(t.Union.Name)
		wrap := g.unionNeedsWrappers(t.Union)
		var enc, dec strings.Builder
		enc.WriteString("\tswitch (v.index()) {\n")
		dec.WriteString("\tuint32_t tag = 0;\n\tif (!r.u32(tag)) return false;\n\tswitch (tag) {\n")
		for i, v := range t.Union.Variants {
			vid := g.ensureCppCodec(v.Type)
			vT := g.cppValueType(v.Type)
			valAccess := fmt.Sprintf("std::get<%d>(v)", i)
			if wrap {
				valAccess += ".value"
			}
			if v.Boxed {
				fmt.Fprintf(&enc, "\tcase %du:\n\t\tif (!%s || !w.u32(%du)) return false;\n\t\treturn %s;\n",
					i, valAccess, i+1, g.emitEncValueExpr(v.Type, vid, "(*"+valAccess+")"))
			} else {
				fmt.Fprintf(&enc, "\tcase %du:\n\t\tif (!w.u32(%du)) return false;\n\t\treturn %s;\n",
					i, i+1, g.emitEncValueExpr(v.Type, vid, valAccess))
			}

			fmt.Fprintf(&dec, "\tcase %du: {\n\t\t%s vv{};\n\t\tif (!dec_%d(r, vv)) return false;\n", i+1, vT, vid)
			if wrap {
				wName := fmt.Sprintf("%s_%s", uName, sanitizeCIdent(v.Name))
				if v.Boxed {
					fmt.Fprintf(&dec, "\t\tout.template emplace<%d>(%s{::logos::ffi::make_box<%s>(std::move(vv))});\n\t\treturn true;\n\t}\n", i, wName, vT)
				} else {
					fmt.Fprintf(&dec, "\t\tout.template emplace<%d>(%s{std::move(vv)});\n\t\treturn true;\n\t}\n", i, wName)
				}
			} else {
				if v.Boxed {
					fmt.Fprintf(&dec, "\t\tout.template emplace<%d>(::logos::ffi::make_box<%s>(std::move(vv)));\n\t\treturn true;\n\t}\n", i, vT)
				} else {
					fmt.Fprintf(&dec, "\t\tout.template emplace<%d>(std::move(vv));\n\t\treturn true;\n\t}\n", i)
				}
			}
		}
		enc.WriteString("\tdefault:\n\t\treturn false;\n\t}")
		dec.WriteString("\tdefault:\n\t\treturn false;\n\t}")
		return enc.String(), dec.String()
	}
	return "\treturn false;", "\treturn false;"
}

func (g *cppGen) emitCppFixedSliceCodec(elem *bindType, elemT string, eid int) (enc, dec string, ok bool) {
	switch elem.Kind {
	case kindBool:
		enc = "\tif (v.size() > 0x7fffffffu) return false;\n\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\tif (v.empty()) return true;\n\tuint8_t* dst = w.alloc(v.size());\n\tif (dst == nullptr) return false;\n\tfor (size_t i = 0; i < v.size(); ++i) dst[i] = v[i] ? 1u : 0u;\n\treturn true;"
		dec = "\tuint32_t n = 0;\n\tif (!r.u32(n)) return false;\n\tout.clear();\n\tif (n == 0u) return true;\n\tif (static_cast<size_t>(n) > r.remaining()) return false;\n\tconst uint8_t* p = r.take(static_cast<size_t>(n));\n\tout.resize(static_cast<size_t>(n));\n\tfor (size_t i = 0; i < static_cast<size_t>(n); ++i) {\n\t\tif (p[i] > 1u) return false;\n\t\tout[i] = (p[i] != 0u);\n\t}\n\treturn true;"
		return enc, dec, true
	case kindInt8, kindUint8:
		enc = "\tif (v.size() > 0x7fffffffu) return false;\n\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\treturn v.empty() || w.bytes(reinterpret_cast<const uint8_t*>(v.data()), v.size());"
		dec = "\tuint32_t n = 0;\n\tif (!r.u32(n)) return false;\n\tout.clear();\n\tif (n == 0u) return true;\n\tif (static_cast<size_t>(n) > r.remaining()) return false;\n\tout.resize(static_cast<size_t>(n));\n\tstd::memcpy(out.data(), r.take(static_cast<size_t>(n)), static_cast<size_t>(n));\n\treturn true;"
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
	enc = fmt.Sprintf("\tif (v.size() > 0x7fffffffu) return false;\n\tif constexpr (std::endian::native == std::endian::little && sizeof(%s) == %du) {\n\t\tif (v.size() > (static_cast<size_t>(-1) - 4u) / %du) return false;\n\t\tsize_t byte_len = v.size() * %du;\n\t\tuint8_t* dst = w.alloc(4u + byte_len);\n\t\tif (dst == nullptr) return false;\n\t\tuint32_t n32 = static_cast<uint32_t>(v.size());\n\t\tstd::memcpy(dst, &n32, 4u);\n\t\tif (byte_len > 0u) std::memcpy(dst + 4u, v.data(), byte_len);\n\t\treturn true;\n\t} else {\n\t\tif (!w.u32(static_cast<uint32_t>(v.size()))) return false;\n\t\tfor (const auto& item : v) {\n\t\t\tif (!enc_%d(w, item)) return false;\n\t\t}\n\t\treturn true;\n\t}",
		elemT, width, width, width, eid)
	dec = fmt.Sprintf("\tuint32_t n = 0;\n\tif (!r.u32(n)) return false;\n\tout.clear();\n\tif (n == 0u) return true;\n\tif (static_cast<size_t>(n) > r.remaining() / %du) return false;\n\tif constexpr (std::endian::native == std::endian::little && sizeof(%s) == %du) {\n\t\tsize_t byte_len = static_cast<size_t>(n) * %du;\n\t\tout.resize(static_cast<size_t>(n));\n\t\tstd::memcpy(out.data(), r.take(byte_len), byte_len);\n\t\treturn true;\n\t} else {\n\t\tout.reserve(static_cast<size_t>(n));\n\t\tfor (uint32_t i = 0; i < n; ++i) {\n\t\t\t%s item{};\n\t\t\tif (!dec_%d(r, item)) return false;\n\t\t\tout.push_back(std::move(item));\n\t\t}\n\t\treturn true;\n\t}",
		width, elemT, width, width, elemT, eid)
	return enc, dec, true
}

func (g *cppGen) emitHandleClass(hd *handleDef) {
	hName := cppTypeIdent(hd.Name)
	reserved := map[string]bool{
		"close":     true,
		"try_close": true,
		"reset":     true,
		"raw_id":    true,
		"release":   true,
	}
	rawMNames := make([]string, len(hd.Methods))
	for i, m := range hd.Methods {
		rawMNames[i] = m.Name
	}
	mNames := uniqueCppIdents(rawMNames, reserved)

	fmt.Fprintf(&g.handleDecl, "class %s {\npublic:\n", hName)
	fmt.Fprintf(&g.handleDecl, "\t%s() noexcept = default;\n", hName)
	fmt.Fprintf(&g.handleDecl, "\texplicit %s(uint64_t id) noexcept : id_(id) {}\n", hName)
	fmt.Fprintf(&g.handleDecl, "\t%s(%s&& other) noexcept : id_(other.id_) { other.id_ = 0; }\n", hName, hName)
	fmt.Fprintf(&g.handleDecl, "\t%s& operator=(%s&& other) noexcept {\n\t\tif (this != &other) {\n\t\t\treset();\n\t\t\tid_ = other.id_;\n\t\t\tother.id_ = 0;\n\t\t}\n\t\treturn *this;\n\t}\n", hName, hName)
	fmt.Fprintf(&g.handleDecl, "\t%s(const %s&) = delete;\n\t%s& operator=(const %s&) = delete;\n", hName, hName, hName, hName)
	fmt.Fprintf(&g.handleDecl, "\t~%s() noexcept { reset(); }\n\n", hName)
	g.handleDecl.WriteString("\tuint64_t raw_id() const noexcept { return id_; }\n")
	g.handleDecl.WriteString("\texplicit operator bool() const noexcept { return id_ != 0; }\n")
	g.handleDecl.WriteString("\tuint64_t release() noexcept { uint64_t id = id_; id_ = 0; return id; }\n")
	fmt.Fprintf(&g.handleDecl, "\tvoid reset() noexcept {\n\t\tif (id_ != 0) {\n\t\t\tchar* emsg = nullptr;\n\t\t\tsize_t elen = 0;\n\t\t\t(void)detail::%s_handle_release(id_, %d, &emsg, &elen);\n\t\t\tif (emsg != nullptr) detail::%s_free(emsg);\n\t\t\tid_ = 0;\n\t\t}\n\t}\n",
		g.p, hd.TypeID, g.p)
	fmt.Fprintf(&g.handleDecl, "\t::logos::ffi::Result<void> try_close() noexcept {\n\t\tchar* emsg = nullptr;\n\t\tsize_t elen = 0;\n\t\tuint64_t cur = id_;\n\t\tint32_t st = detail::%s_handle_release(cur, %d, &emsg, &elen);\n\t\tif (st == 0) {\n\t\t\tid_ = 0;\n\t\t\treturn ::logos::ffi::Result<void>::ok();\n\t\t}\n\t\t::logos::ffi::Error err = detail::take_c_error(st, emsg, elen);\n\t\treturn ::logos::ffi::Result<void>::err(std::move(err));\n\t}\n",
		g.p, hd.TypeID)
	g.handleDecl.WriteString("\tvoid close() { try_close().value_or_throw(); }\n")

	for i, m := range hd.Methods {
		mn := mNames[i]
		tryName := "try_" + mn
		sigParams, pNames, fwdArgs := g.callableSignature(m)
		retT := g.cppReturnType(m)
		fmt.Fprintf(&g.handleDecl, "\n\t::logos::ffi::Result<%s> %s(%s) const;\n", retT, tryName, sigParams)
		fmt.Fprintf(&g.handleDecl, "\t%s %s(%s) const;\n", retT, mn, sigParams)

		g.emitCallableImpl(m, hName+"::"+tryName, hName+"::"+mn, " const", retT, sigParams, pNames, fwdArgs)
	}
	g.handleDecl.WriteString("\nprivate:\n\tuint64_t id_{0};\n};\n\n")
}

func (g *cppGen) emitTopLevelFuncs() {
	rawNames := make([]string, len(g.s.Funcs))
	for i, fn := range g.s.Funcs {
		rawNames[i] = fn.Name
	}
	fnNames := uniqueCppIdents(rawNames, map[string]bool{"make_box": true})
	for i, fn := range g.s.Funcs {
		name := fnNames[i]
		tryName := "try_" + name
		sigParams, pNames, fwdArgs := g.callableSignature(fn)
		retT := g.cppReturnType(fn)
		g.emitCallableImpl(fn, tryName, name, "", retT, sigParams, pNames, fwdArgs)
	}
}

func (g *cppGen) callableSignature(op *bindFunc) (sigParams string, pNames []string, fwdArgs string) {
	rawP := make([]string, len(op.Params))
	for i, p := range op.Params {
		rawP[i] = p.Name
	}
	pNames = uniqueCppIdents(rawP, map[string]bool{"token": true, "w": true, "r": true, "st": true})
	var decls []string
	var fwds []string
	if op.WithContext {
		decls = append(decls, "const ::logos::ffi::CancelToken& token")
		fwds = append(fwds, "token")
	}
	for i, p := range op.Params {
		decls = append(decls, fmt.Sprintf("%s %s", g.cppParamType(p.Type), pNames[i]))
		fwds = append(fwds, pNames[i])
	}
	return strings.Join(decls, ", "), pNames, strings.Join(fwds, ", ")
}

func (g *cppGen) emitCallableImpl(op *bindFunc, tryQualName, throwQualName, cvSuffix, retT, sigParams string, pNames []string, fwdArgs string) {
	dst := &g.funcDefs
	if op.Recv != nil {
		dst = &g.handleDefs
	}

	if op.FastSym != "" {
		g.emitFastCppImpl(dst, op, tryQualName, cvSuffix, retT, sigParams, pNames)
	} else if op.Stream != nil {
		g.emitStreamCppImpl(dst, op, tryQualName, cvSuffix, retT, sigParams, pNames)
	} else {
		g.emitWireCppImpl(dst, op, tryQualName, cvSuffix, retT, sigParams, pNames)
	}

	if retT == "void" {
		fmt.Fprintf(dst, "\ninline void %s(%s)%s {\n\t%s(%s).value_or_throw();\n}\n",
			throwQualName, sigParams, cvSuffix, tryQualName, fwdArgs)
	} else {
		fmt.Fprintf(dst, "\ninline %s %s(%s)%s {\n\treturn %s(%s).value_or_throw();\n}\n",
			retT, throwQualName, sigParams, cvSuffix, tryQualName, fwdArgs)
	}
}

func (g *cppGen) emitFastCppImpl(dst *strings.Builder, op *bindFunc, tryQualName, cvSuffix, retT, sigParams string, pNames []string) {
	var extParams []string
	var callArgs []string
	if op.Recv != nil {
		extParams = append(extParams, "uint64_t")
		callArgs = append(callArgs, "id_")
	}
	for i, p := range op.Params {
		extParams = append(extParams, g.fastABICppType(p.Type))
		switch p.Type.Kind {
		case kindBool:
			callArgs = append(callArgs, fmt.Sprintf("(%s ? uint8_t{1} : uint8_t{0})", pNames[i]))
		case kindHandle:
			if p.Type.Nullable {
				callArgs = append(callArgs, fmt.Sprintf("(%s != nullptr ? %s->raw_id() : uint64_t{0})", pNames[i], pNames[i]))
			} else {
				callArgs = append(callArgs, pNames[i]+".raw_id()")
			}
		default:
			callArgs = append(callArgs, fmt.Sprintf("static_cast<%s>(%s)", g.fastABICppType(p.Type), pNames[i]))
		}
	}
	if len(op.Results) == 1 {
		extParams = append(extParams, g.fastABICppType(op.Results[0])+"*")
		callArgs = append(callArgs, "&fast_out")
	}
	extParams = append(extParams, "char**", "size_t*")
	callArgs = append(callArgs, "&emsg", "&elen")
	fmt.Fprintf(&g.extProtos, "extern \"C\" int32_t %s(%s);\n", op.FastSym, strings.Join(extParams, ", "))

	fmt.Fprintf(dst, "\ninline ::logos::ffi::Result<%s> %s(%s)%s {\n\tchar* emsg = nullptr;\n\tsize_t elen = 0;\n",
		retT, tryQualName, sigParams, cvSuffix)
	if len(op.Results) == 1 {
		fmt.Fprintf(dst, "\t%s fast_out = 0;\n", g.fastABICppType(op.Results[0]))
	}
	fmt.Fprintf(dst, "\tint32_t st = detail::%s(%s);\n", op.FastSym, strings.Join(callArgs, ", "))
	fmt.Fprintf(dst, "\tif (st != 0) {\n\t\treturn ::logos::ffi::Result<%s>::err(detail::take_c_error(st, emsg, elen));\n\t}\n", retT)
	if len(op.Results) == 0 {
		dst.WriteString("\treturn ::logos::ffi::Result<void>::ok();\n}\n")
		return
	}
	rt := op.Results[0]
	switch rt.Kind {
	case kindBool:
		fmt.Fprintf(dst, "\treturn ::logos::ffi::Result<%s>::ok(fast_out != 0u);\n}\n", retT)
	case kindHandle:
		hName := cppTypeIdent(rt.Handle.Name)
		if rt.Nullable {
			fmt.Fprintf(dst, "\tif (fast_out == 0u) return ::logos::ffi::Result<%s>::ok(std::nullopt);\n\treturn ::logos::ffi::Result<%s>::ok(%s(fast_out));\n}\n", retT, retT, hName)
		} else {
			fmt.Fprintf(dst, "\treturn ::logos::ffi::Result<%s>::ok(%s(fast_out));\n}\n", retT, hName)
		}
	default:
		fmt.Fprintf(dst, "\treturn ::logos::ffi::Result<%s>::ok(static_cast<%s>(fast_out));\n}\n", retT, retT)
	}
}

func (g *cppGen) emitWireCppImpl(dst *strings.Builder, op *bindFunc, tryQualName, cvSuffix, retT, sigParams string, pNames []string) {
	fmt.Fprintf(dst, "\ninline ::logos::ffi::Result<%s> %s(%s)%s {\n", retT, tryQualName, sigParams, cvSuffix)
	if op.WithContext {
		fmt.Fprintf(dst, "\tif (!detail::accepts_cancel_token(token)) {\n\t\treturn ::logos::ffi::Result<%s>::err(detail::foreign_cancel_token_error());\n\t}\n", retT)
	}
	dst.WriteString("\tuint8_t in_stack[1024] = {};\n\t::logos::ffi::WireWriter w(in_stack, sizeof(in_stack));\n")
	if op.Recv != nil {
		fmt.Fprintf(dst, "\tif (!w.u64(id_)) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to encode receiver\"});\n\t}\n", retT)
	}
	for i, p := range op.Params {
		cid := g.ensureCppCodec(p.Type)
		fmt.Fprintf(dst, "\tif (!%s) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to encode argument %d\"});\n\t}\n",
			g.emitEncArgExpr(p.Type, cid, pNames[i]), retT, i)
	}
	tokExpr := "uint64_t{0}"
	if op.WithContext {
		tokExpr = "token.raw_id()"
	}
	fmt.Fprintf(dst, "\tuint8_t out_stack[1024];\n\tuint8_t* out_ptr = nullptr;\n\tsize_t out_len = 0;\n\tint32_t st = detail::%s_call(%d, %s, w.data(), w.size(), out_stack, sizeof(out_stack), &out_ptr, &out_len);\n",
		g.p, op.OpID, tokExpr)
	fmt.Fprintf(dst, "\tif (st != 0) {\n\t\treturn ::logos::ffi::Result<%s>::err(detail::take_wire_error(st, out_ptr, out_len, out_stack));\n\t}\n", retT)
	fmt.Fprintf(dst, "\tdetail::OutGuard out_guard{out_ptr, out_stack};\n\t(void)out_guard;\n")
	if len(op.Results) == 0 {
		dst.WriteString("\treturn ::logos::ffi::Result<void>::ok();\n}\n")
		return
	}
	dst.WriteString("\t::logos::ffi::WireReader r(out_ptr, out_len);\n")
	if len(op.Results) == 1 {
		rcid := g.ensureCppCodec(op.Results[0])
		fmt.Fprintf(dst, "\t%s res{};\n\tif (!detail::dec_%d(r, res) || !r.end()) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to decode result\"});\n\t}\n\treturn ::logos::ffi::Result<%s>::ok(std::move(res));\n}\n",
			retT, rcid, retT, retT)
		return
	}
	for i, rt := range op.Results {
		rcid := g.ensureCppCodec(rt)
		fmt.Fprintf(dst, "\t%s r%d{};\n\tif (!detail::dec_%d(r, r%d)) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to decode result %d\"});\n\t}\n",
			g.cppValueType(rt), i, rcid, i, retT, i)
	}
	fmt.Fprintf(dst, "\tif (!r.end()) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"trailing bytes in result payload\"});\n\t}\n", retT)
	var tupleMoves []string
	for i := range len(op.Results) {
		tupleMoves = append(tupleMoves, fmt.Sprintf("std::move(r%d)", i))
	}
	fmt.Fprintf(dst, "\treturn ::logos::ffi::Result<%s>::ok(%s{%s});\n}\n", retT, retT, strings.Join(tupleMoves, ", "))
}

func (g *cppGen) emitStreamCppImpl(dst *strings.Builder, op *bindFunc, tryQualName, cvSuffix, retT, sigParams string, pNames []string) {
	ecid := g.ensureCppCodec(op.Stream.Elem)
	fmt.Fprintf(dst, "\ninline ::logos::ffi::Result<%s> %s(%s)%s {\n", retT, tryQualName, sigParams, cvSuffix)
	if op.WithContext {
		fmt.Fprintf(dst, "\tif (!detail::accepts_cancel_token(token)) {\n\t\treturn ::logos::ffi::Result<%s>::err(detail::foreign_cancel_token_error());\n\t}\n", retT)
	}
	dst.WriteString("\tuint8_t in_stack[1024] = {};\n\t::logos::ffi::WireWriter w(in_stack, sizeof(in_stack));\n")
	if op.Recv != nil {
		fmt.Fprintf(dst, "\tif (!w.u64(id_)) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to encode receiver\"});\n\t}\n", retT)
	}
	for i, p := range op.Params {
		cid := g.ensureCppCodec(p.Type)
		fmt.Fprintf(dst, "\tif (!%s) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to encode argument %d\"});\n\t}\n",
			g.emitEncArgExpr(p.Type, cid, pNames[i]), retT, i)
	}
	tokExpr := "uint64_t{0}"
	if op.WithContext {
		tokExpr = "token.raw_id()"
	}
	fmt.Fprintf(dst, "\tuint8_t out_stack[32];\n\tuint8_t* out_ptr = nullptr;\n\tsize_t out_len = 0;\n\tint32_t st = detail::%s_call(%d, %s, w.data(), w.size(), out_stack, sizeof(out_stack), &out_ptr, &out_len);\n",
		g.p, op.OpID, tokExpr)
	fmt.Fprintf(dst, "\tif (st != 0) {\n\t\treturn ::logos::ffi::Result<%s>::err(detail::take_wire_error(st, out_ptr, out_len, out_stack));\n\t}\n", retT)
	fmt.Fprintf(dst, "\tdetail::OutGuard out_guard{out_ptr, out_stack};\n\t(void)out_guard;\n")
	fmt.Fprintf(dst, "\t::logos::ffi::WireReader r(out_ptr, out_len);\n\tuint64_t sid = 0;\n\tif (!r.u64(sid) || !r.end()) {\n\t\treturn ::logos::ffi::Result<%s>::err(::logos::ffi::Error{::logos::ffi::ErrorCode::WireError, \"failed to decode stream handle\"});\n\t}\n", retT)
	fmt.Fprintf(dst, "\treturn ::logos::ffi::Result<%s>::ok(%s(sid, &detail::dec_%d));\n}\n", retT, retT, ecid)
}

func (g *cppGen) renderHeader() string {
	var b strings.Builder
	guard := strings.ToUpper(g.p) + "_BINDINGS_HPP"
	fmt.Fprintf(&b, "// Code generated by logos bind. DO NOT EDIT.\n#ifndef %s\n#define %s\n\n", guard, guard)
	b.WriteString(`#include <array>
#include <bit>
#include <cstddef>
#include <cstdint>
#include <cstdlib>
#include <cstring>
#include <iterator>
#include <map>
#include <optional>
#include <span>
#include <stdexcept>
#include <string>
#include <string_view>
#include <tuple>
#include <utility>
#include <variant>
#include <vector>

#ifndef LOGOS_FFI_CPP20_RUNTIME_DEFINED
#define LOGOS_FFI_CPP20_RUNTIME_DEFINED

namespace logos::ffi {

enum class ErrorCode : int32_t {
	Ok = 0,
	GoError = 1,
	Panic = 2,
	InvalidHandle = 3,
	WireError = 4,
};

struct Error {
	ErrorCode code{ErrorCode::Ok};
	std::string message{};
};

class LogosException : public std::runtime_error {
public:
	LogosException(ErrorCode code, const std::string& msg)
		: std::runtime_error(msg), code_(code) {}
	ErrorCode code() const noexcept { return code_; }
private:
	ErrorCode code_;
};

class GoError : public LogosException {
public:
	explicit GoError(const std::string& msg) : LogosException(ErrorCode::GoError, msg) {}
};

class PanicError : public LogosException {
public:
	explicit PanicError(const std::string& msg) : LogosException(ErrorCode::Panic, msg) {}
};

class InvalidHandleError : public LogosException {
public:
	explicit InvalidHandleError(const std::string& msg) : LogosException(ErrorCode::InvalidHandle, msg) {}
};

class WireError : public LogosException {
public:
	explicit WireError(const std::string& msg) : LogosException(ErrorCode::WireError, msg) {}
};

[[noreturn]] inline void throw_error(const Error& err) {
	switch (err.code) {
	case ErrorCode::GoError:
		throw GoError(err.message);
	case ErrorCode::Panic:
		throw PanicError(err.message);
	case ErrorCode::InvalidHandle:
		throw InvalidHandleError(err.message);
	default:
		throw WireError(err.message);
	}
}

template <typename T>
class Result {
public:
	static Result ok(T val) { return Result(std::in_place_index<0>, std::move(val)); }
	static Result err(Error e) { return Result(std::in_place_index<1>, std::move(e)); }

	bool has_value() const noexcept { return data_.index() == 0; }
	explicit operator bool() const noexcept { return has_value(); }

	T& value() & {
		if (!has_value()) throw_error(std::get<1>(data_));
		return std::get<0>(data_);
	}
	const T& value() const & {
		if (!has_value()) throw_error(std::get<1>(data_));
		return std::get<0>(data_);
	}
	T&& value() && {
		if (!has_value()) throw_error(std::get<1>(data_));
		return std::move(std::get<0>(data_));
	}
	T value_or_throw() && {
		if (!has_value()) throw_error(std::get<1>(data_));
		return std::move(std::get<0>(data_));
	}
	const Error& error() const & { return std::get<1>(data_); }

private:
	template <size_t I, typename Arg>
	Result(std::in_place_index_t<I> idx, Arg&& arg) : data_(idx, std::forward<Arg>(arg)) {}
	std::variant<T, Error> data_;
};

template <>
class Result<void> {
public:
	static Result ok() noexcept { return Result(std::nullopt); }
	static Result err(Error e) { return Result(std::optional<Error>(std::move(e))); }

	bool has_value() const noexcept { return !err_.has_value(); }
	explicit operator bool() const noexcept { return has_value(); }

	void value() const {
		if (err_.has_value()) throw_error(*err_);
	}
	void value_or_throw() const { value(); }
	const Error& error() const & { return *err_; }

private:
	explicit Result(std::optional<Error> e) : err_(std::move(e)) {}
	std::optional<Error> err_;
};

template <typename T>
class Box {
public:
	Box() noexcept = default;
	Box(std::nullptr_t) noexcept : ptr_(nullptr) {}
	explicit Box(T value) : ptr_(new T(std::move(value))) {}
	Box(const Box& other) : ptr_(other.ptr_ ? new T(*other.ptr_) : nullptr) {}
	Box(Box&& other) noexcept : ptr_(other.ptr_) { other.ptr_ = nullptr; }
	Box& operator=(const Box& other) {
		if (this != &other) {
			T* next = other.ptr_ ? new T(*other.ptr_) : nullptr;
			delete ptr_;
			ptr_ = next;
		}
		return *this;
	}
	Box& operator=(Box&& other) noexcept {
		if (this != &other) {
			delete ptr_;
			ptr_ = other.ptr_;
			other.ptr_ = nullptr;
		}
		return *this;
	}
	~Box() { delete ptr_; }

	explicit operator bool() const noexcept { return ptr_ != nullptr; }
	bool has_value() const noexcept { return ptr_ != nullptr; }
	T* get() noexcept { return ptr_; }
	const T* get() const noexcept { return ptr_; }
	T& operator*() { return *ptr_; }
	const T& operator*() const { return *ptr_; }
	T* operator->() noexcept { return ptr_; }
	const T* operator->() const noexcept { return ptr_; }
	void reset() noexcept {
		delete ptr_;
		ptr_ = nullptr;
	}

private:
	T* ptr_{nullptr};
};

template <typename T, typename... Args>
inline Box<T> make_box(Args&&... args) {
	return Box<T>(T{std::forward<Args>(args)...});
}

class WireWriter {
public:
	WireWriter(uint8_t* stack, size_t cap) noexcept
		: data_(stack), len_(0), cap_(cap), stack_(stack) {}
	WireWriter(const WireWriter&) = delete;
	WireWriter& operator=(const WireWriter&) = delete;
	~WireWriter() {
		if (data_ != nullptr && data_ != stack_) {
			std::free(data_);
		}
	}

	const uint8_t* data() const noexcept { return data_; }
	size_t size() const noexcept { return len_; }

	uint8_t* alloc(size_t n) noexcept {
		if (!reserve(n)) return nullptr;
		uint8_t* p = data_ + len_;
		len_ += n;
		return p;
	}
	bool bytes(const uint8_t* src, size_t n) noexcept {
		if (n == 0) return true;
		if (src == nullptr || !reserve(n)) return false;
		std::memcpy(data_ + len_, src, n);
		len_ += n;
		return true;
	}
	bool u8(uint8_t v) noexcept { return bytes(&v, 1); }
	bool u16(uint16_t v) noexcept {
		uint8_t b[2] = {
			static_cast<uint8_t>(v & 0xffu),
			static_cast<uint8_t>((v >> 8) & 0xffu),
		};
		return bytes(b, 2);
	}
	bool u32(uint32_t v) noexcept {
		uint8_t b[4] = {
			static_cast<uint8_t>(v & 0xffu),
			static_cast<uint8_t>((v >> 8) & 0xffu),
			static_cast<uint8_t>((v >> 16) & 0xffu),
			static_cast<uint8_t>((v >> 24) & 0xffu),
		};
		return bytes(b, 4);
	}
	bool u64(uint64_t v) noexcept {
		uint8_t b[8] = {
			static_cast<uint8_t>(v & 0xffu),
			static_cast<uint8_t>((v >> 8) & 0xffu),
			static_cast<uint8_t>((v >> 16) & 0xffu),
			static_cast<uint8_t>((v >> 24) & 0xffu),
			static_cast<uint8_t>((v >> 32) & 0xffu),
			static_cast<uint8_t>((v >> 40) & 0xffu),
			static_cast<uint8_t>((v >> 48) & 0xffu),
			static_cast<uint8_t>((v >> 56) & 0xffu),
		};
		return bytes(b, 8);
	}

private:
	bool reserve(size_t extra) noexcept {
		if (extra > (static_cast<size_t>(-1) - len_)) return false;
		size_t need = len_ + extra;
		if (need <= cap_) return true;
		size_t next = cap_ > 0 ? cap_ : 256u;
		while (next < need) {
			if (next > static_cast<size_t>(-1) / 2u) {
				next = need;
				break;
			}
			next *= 2u;
		}
		uint8_t* buf = nullptr;
		if (data_ == stack_) {
			buf = static_cast<uint8_t*>(std::malloc(next));
			if (buf == nullptr) return false;
			if (len_ > 0) std::memcpy(buf, stack_, len_);
		} else {
			buf = static_cast<uint8_t*>(std::realloc(data_, next));
			if (buf == nullptr) return false;
		}
		data_ = buf;
		cap_ = next;
		return true;
	}

	uint8_t* data_;
	size_t len_;
	size_t cap_;
	uint8_t* stack_;
};

class WireReader {
public:
	WireReader(const uint8_t* data, size_t len) noexcept
		: data_(data), len_(len), off_(0) {}

	size_t remaining() const noexcept { return len_ - off_; }
	bool end() const noexcept { return off_ == len_; }

	const uint8_t* take(size_t n) noexcept {
		const uint8_t* p = data_ + off_;
		off_ += n;
		return p;
	}
	bool u8(uint8_t& out) noexcept {
		if (remaining() < 1) return false;
		out = data_[off_++];
		return true;
	}
	bool u16(uint16_t& out) noexcept {
		if (remaining() < 2) return false;
		const uint8_t* p = take(2);
		out = static_cast<uint16_t>(p[0]) | (static_cast<uint16_t>(p[1]) << 8);
		return true;
	}
	bool u32(uint32_t& out) noexcept {
		if (remaining() < 4) return false;
		const uint8_t* p = take(4);
		out = static_cast<uint32_t>(p[0]) |
			(static_cast<uint32_t>(p[1]) << 8) |
			(static_cast<uint32_t>(p[2]) << 16) |
			(static_cast<uint32_t>(p[3]) << 24);
		return true;
	}
	bool u64(uint64_t& out) noexcept {
		if (remaining() < 8) return false;
		const uint8_t* p = take(8);
		out = static_cast<uint64_t>(p[0]) |
			(static_cast<uint64_t>(p[1]) << 8) |
			(static_cast<uint64_t>(p[2]) << 16) |
			(static_cast<uint64_t>(p[3]) << 24) |
			(static_cast<uint64_t>(p[4]) << 32) |
			(static_cast<uint64_t>(p[5]) << 40) |
			(static_cast<uint64_t>(p[6]) << 48) |
			(static_cast<uint64_t>(p[7]) << 56);
		return true;
	}

private:
	const uint8_t* data_;
	size_t len_;
	size_t off_;
};

class CancelToken {
public:
	using CancelFn = void (*)(uint64_t) noexcept;
	using CloseFn = void (*)(uint64_t) noexcept;

	CancelToken() noexcept = default;
	CancelToken(uint64_t id, CancelFn cancel_fn, CloseFn close_fn) noexcept
		: id_(id), cancel_fn_(cancel_fn), close_fn_(close_fn) {}
	static CancelToken none() noexcept { return CancelToken{}; }

	CancelToken(CancelToken&& other) noexcept
		: id_(other.id_), cancel_fn_(other.cancel_fn_), close_fn_(other.close_fn_) {
		other.id_ = 0;
	}
	CancelToken& operator=(CancelToken&& other) noexcept {
		if (this != &other) {
			close();
			id_ = other.id_;
			cancel_fn_ = other.cancel_fn_;
			close_fn_ = other.close_fn_;
			other.id_ = 0;
		}
		return *this;
	}
	CancelToken(const CancelToken&) = delete;
	CancelToken& operator=(const CancelToken&) = delete;
	~CancelToken() noexcept { close(); }

	uint64_t raw_id() const noexcept { return id_; }
	bool owned_by(CancelFn cancel_fn) const noexcept { return cancel_fn_ == cancel_fn; }
	void cancel() const noexcept {
		if (id_ != 0 && cancel_fn_ != nullptr) {
			cancel_fn_(id_);
		}
	}
	void close() noexcept {
		if (id_ != 0 && close_fn_ != nullptr) {
			close_fn_(id_);
		}
		id_ = 0;
	}

private:
	uint64_t id_{0};
	CancelFn cancel_fn_{nullptr};
	CloseFn close_fn_{nullptr};
};

struct StreamEnd {};

template <typename T, typename Ops>
class Stream {
public:
	using DecoderFn = bool (*)(WireReader&, T&);

	Stream() noexcept = default;
	Stream(uint64_t id, DecoderFn dec) noexcept : id_(id), dec_(dec) {}
	Stream(Stream&& other) noexcept : id_(other.id_), dec_(other.dec_) { other.id_ = 0; }
	Stream& operator=(Stream&& other) noexcept {
		if (this != &other) {
			close();
			id_ = other.id_;
			dec_ = other.dec_;
			other.id_ = 0;
		}
		return *this;
	}
	Stream(const Stream&) = delete;
	Stream& operator=(const Stream&) = delete;
	~Stream() noexcept { close(); }

	void close() noexcept {
		if (id_ != 0) {
			Ops::close_stream(id_);
			id_ = 0;
		}
	}

	Result<std::optional<T>> try_next() {
		if (id_ == 0 || dec_ == nullptr) {
			return Result<std::optional<T>>::ok(std::nullopt);
		}
		uint8_t scratch[1024];
		uint8_t* out_ptr = nullptr;
		size_t out_len = 0;
		uint8_t present = 0;
		int32_t st = Ops::next_item(id_, scratch, sizeof(scratch), &out_ptr, &out_len, &present);
		if (st != 0) {
			id_ = 0;
			return Result<std::optional<T>>::err(Ops::take_error(st, out_ptr, out_len, scratch));
		}
		if (present == 0u) {
			id_ = 0;
			if (out_ptr != nullptr && out_ptr != scratch) {
				Ops::free_mem(out_ptr);
			}
			return Result<std::optional<T>>::ok(std::nullopt);
		}
		WireReader r(out_ptr, out_len);
		T item{};
		bool ok = dec_(r, item) && r.end();
		if (out_ptr != nullptr && out_ptr != scratch) {
			Ops::free_mem(out_ptr);
		}
		if (!ok) {
			close();
			return Result<std::optional<T>>::err(Error{ErrorCode::WireError, "failed to decode stream item"});
		}
		return Result<std::optional<T>>::ok(std::optional<T>(std::move(item)));
	}

	std::optional<T> next() {
		return try_next().value_or_throw();
	}

	class Iterator {
	public:
		using iterator_category = std::input_iterator_tag;
		using value_type = T;
		using difference_type = std::ptrdiff_t;

		Iterator() noexcept = default;
		explicit Iterator(Stream* s) : stream_(s) { advance(); }

		T& operator*() { return *current_; }
		const T& operator*() const { return *current_; }
		T* operator->() { return &(*current_); }

		Iterator& operator++() {
			advance();
			return *this;
		}
		void operator++(int) { ++(*this); }

		bool operator==(StreamEnd) const noexcept { return !current_.has_value(); }
		bool operator!=(StreamEnd) const noexcept { return current_.has_value(); }

	private:
		void advance() {
			if (stream_ == nullptr) {
				current_.reset();
				return;
			}
			current_ = stream_->next();
			if (!current_.has_value()) {
				stream_ = nullptr;
			}
		}

		Stream* stream_{nullptr};
		std::optional<T> current_{};
	};

	Iterator begin() { return Iterator(this); }
	StreamEnd end() const noexcept { return StreamEnd{}; }

private:
	uint64_t id_{0};
	DecoderFn dec_{nullptr};
};

} // namespace logos::ffi

#endif // LOGOS_FFI_CPP20_RUNTIME_DEFINED

`)

	fmt.Fprintf(&b, "namespace logos::%s {\n\n", g.ns)
	b.WriteString("namespace detail {\n")
	fmt.Fprintf(&b, "extern \"C\" void %s_free(void* ptr);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" int32_t %s_handle_release(uint64_t id, int32_t expected_type, char** err_ptr, size_t* err_len);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" uint64_t %s_token_new(void);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" void %s_token_cancel(uint64_t token);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" void %s_token_close(uint64_t token);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" int32_t %s_stream_next(uint64_t stream_id, uint8_t* scratch_ptr, size_t scratch_cap, uint8_t** out_ptr, size_t* out_len, uint8_t* has_item);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" int32_t %s_stream_close(uint64_t stream_id);\n", g.p)
	fmt.Fprintf(&b, "extern \"C\" int32_t %s_call(int32_t op, uint64_t token, const uint8_t* in_ptr, size_t in_len, uint8_t* scratch_ptr, size_t scratch_cap, uint8_t** out_ptr, size_t* out_len);\n", g.p)
	if g.extProtos.Len() > 0 {
		b.WriteString(g.extProtos.String())
	}

	detailHelpers := `
struct OutGuard {
	uint8_t* ptr;
	uint8_t* stack;
	~OutGuard() {
		if (ptr != nullptr && ptr != stack) {
			__CPREFIX___free(ptr);
		}
	}
};

inline ::logos::ffi::Error take_c_error(int32_t st, char* msg, size_t len) {
	::logos::ffi::Error err;
	err.code = static_cast<::logos::ffi::ErrorCode>(st);
	if (msg != nullptr) {
		if (len > 0) err.message.assign(msg, len);
		__CPREFIX___free(msg);
	}
	return err;
}

inline ::logos::ffi::Error take_wire_error(int32_t st, uint8_t* ptr, size_t len, uint8_t* stack) {
	::logos::ffi::Error err;
	err.code = static_cast<::logos::ffi::ErrorCode>(st);
	if (ptr != nullptr && len > 0) {
		err.message.assign(reinterpret_cast<const char*>(ptr), len);
	}
	if (ptr != nullptr && ptr != stack) {
		__CPREFIX___free(ptr);
	}
	return err;
}

inline void cancel_token_fn(uint64_t id) noexcept { __CPREFIX___token_cancel(id); }
inline void close_token_fn(uint64_t id) noexcept { __CPREFIX___token_close(id); }
inline bool accepts_cancel_token(const ::logos::ffi::CancelToken& token) noexcept {
	return token.raw_id() == 0 || token.owned_by(&cancel_token_fn);
}
inline ::logos::ffi::Error foreign_cancel_token_error() {
	return ::logos::ffi::Error{::logos::ffi::ErrorCode::InvalidHandle, "foreign cancellation token"};
}

struct StreamOps {
	static int32_t next_item(uint64_t id, uint8_t* scratch, size_t cap, uint8_t** out_ptr, size_t* out_len, uint8_t* present) noexcept {
		return __CPREFIX___stream_next(id, scratch, cap, out_ptr, out_len, present);
	}
	static void close_stream(uint64_t id) noexcept {
		(void)__CPREFIX___stream_close(id);
	}
	static void free_mem(void* p) noexcept {
		__CPREFIX___free(p);
	}
	static ::logos::ffi::Error take_error(int32_t st, uint8_t* ptr, size_t len, uint8_t* stack) {
		return take_wire_error(st, ptr, len, stack);
	}
};
`
	b.WriteString(strings.ReplaceAll(detailHelpers, "__CPREFIX__", g.p))
	b.WriteString("} // namespace detail\n\n")

	// Export convenient aliases into logos::<pkg> whenever they do not collide with package types.
	for _, alias := range []struct{ local, target string }{
		{"ErrorCode", "::logos::ffi::ErrorCode"},
		{"FfiError", "::logos::ffi::Error"},
		{"LogosException", "::logos::ffi::LogosException"},
		{"GoError", "::logos::ffi::GoError"},
		{"PanicError", "::logos::ffi::PanicError"},
		{"InvalidHandleError", "::logos::ffi::InvalidHandleError"},
		{"WireError", "::logos::ffi::WireError"},
		{"CancelToken", "::logos::ffi::CancelToken"},
	} {
		if !g.usedTypes[alias.local] {
			fmt.Fprintf(&b, "using %s = %s;\n", alias.local, alias.target)
		}
	}
	if !g.usedTypes["Result"] {
		b.WriteString("template <typename T> using Result = ::logos::ffi::Result<T>;\n")
	}
	if !g.usedTypes["Box"] {
		b.WriteString("template <typename T> using Box = ::logos::ffi::Box<T>;\n")
	}
	if !g.usedTypes["Stream"] {
		b.WriteString("template <typename T> using Stream = ::logos::ffi::Stream<T, detail::StreamOps>;\n")
	}
	b.WriteString("using ::logos::ffi::make_box;\n")
	fmt.Fprintf(&b, "\ninline ::logos::ffi::CancelToken new_cancel_token() {\n\treturn ::logos::ffi::CancelToken(detail::%s_token_new(), &detail::cancel_token_fn, &detail::close_token_fn);\n}\n\n", g.p)

	if g.fwdDecls.Len() > 0 {
		b.WriteString(g.fwdDecls.String())
		b.WriteByte('\n')
	}
	if g.typeDefs.Len() > 0 {
		b.WriteString(g.typeDefs.String())
	}
	if g.handleDecl.Len() > 0 {
		b.WriteString(g.handleDecl.String())
	}

	if g.codecProt.Len() > 0 {
		b.WriteString("namespace detail {\n")
		b.WriteString(g.codecProt.String())
		b.WriteString(g.codecDefs.String())
		b.WriteString("} // namespace detail\n")
	}

	if g.handleDefs.Len() > 0 {
		b.WriteString(g.handleDefs.String())
	}
	if g.funcDefs.Len() > 0 {
		b.WriteString(g.funcDefs.String())
	}

	fmt.Fprintf(&b, "\n} // namespace logos::%s\n\n#endif // %s\n", g.ns, guard)
	return b.String()
}

func (g *cppGen) renderPkgConfig() string {
	libsPrivate := ""
	if g.goos == "linux" {
		libsPrivate = "\nLibs.private: -pthread -ldl"
	}
	return fmt.Sprintf(`prefix=${pcfiledir}/..
includedir=${prefix}/include
libdir=${prefix}/lib

Name: %s-cpp
Description: LoGOs C++20 bindings for %s
Version: 0.1.0
Cflags: -I${includedir} -std=c++20
Libs: -L${libdir} -l%s%s
`, g.p, g.s.ImportPath, g.s.cppLibrary(), libsPrivate)
}

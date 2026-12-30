// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

type nodejsArtifacts struct {
	AddonName   string
	NapiShimC   []byte
	PackageJSON []byte
	IndexJS     []byte
	IndexMJS    []byte
	IndexDTS    []byte
}

type nodeGen struct {
	s           *nativeSchema
	p           string
	addonFile   string
	codecIDs    map[string]int
	cExtProtos  strings.Builder
	cFastFns    strings.Builder
	cPropDescs  strings.Builder
	jsCodecs    strings.Builder
	jsApi       strings.Builder
	cjsExports  []string
	esmReexport []string
	dtsTypes    strings.Builder
	dtsApi      strings.Builder
	usedNames   map[string]bool
}

var jsReservedWords = map[string]bool{
	"arguments": true, "await": true, "boolean": true, "break": true, "byte": true,
	"case": true, "catch": true, "char": true, "class": true, "const": true,
	"continue": true, "debugger": true, "default": true, "delete": true, "do": true,
	"double": true, "else": true, "enum": true, "eval": true, "export": true,
	"extends": true, "false": true, "final": true, "finally": true, "float": true,
	"for": true, "function": true, "goto": true, "if": true, "implements": true,
	"import": true, "in": true, "instanceof": true, "int": true, "interface": true,
	"let": true, "long": true, "native": true, "new": true, "null": true,
	"package": true, "private": true, "protected": true, "public": true,
	"return": true, "short": true, "static": true, "super": true, "switch": true,
	"synchronized": true, "this": true, "throw": true, "throws": true,
	"transient": true, "true": true, "try": true, "typeof": true, "undefined": true,
	"var": true, "void": true, "volatile": true, "while": true, "with": true,
	"yield": true, "Object": true, "Error": true, "Map": true, "Promise": true,
	"BigInt": true, "Buffer": true, "Uint8Array": true,
}

func camelIdent(raw string) string {
	pas := pascalIdent(raw)
	if pas == "" {
		return "v"
	}
	// Lowercase leading uppercase acronym or first rune ("URLPath" -> "urlPath", "FastMul" -> "fastMul").
	runes := []rune(pas)
	if len(runes) == 1 {
		out := strings.ToLower(pas)
		if jsReservedWords[out] {
			return out + "_"
		}
		return out
	}
	i := 0
	for i < len(runes) && unicode.IsUpper(runes[i]) {
		i++
	}
	var out string
	if i <= 1 {
		r, n := utf8.DecodeRuneInString(pas)
		out = string(unicode.ToLower(r)) + pas[n:]
	} else if i == len(runes) {
		out = strings.ToLower(pas)
	} else {
		out = strings.ToLower(string(runes[:i-1])) + string(runes[i-1:])
	}
	if jsReservedWords[out] {
		return out + "_"
	}
	return out
}

func tsTypeIdent(raw string) string {
	id := pascalIdent(raw)
	if jsReservedWords[id] {
		return id + "_"
	}
	return id
}

func uniqueJSIdents(names []string, reserved map[string]bool) []string {
	candidates := make([]string, len(names))
	for i, raw := range names {
		id := camelIdent(raw)
		if reserved != nil && reserved[id] {
			id += "Fn"
		}
		candidates[i] = id
	}
	return uniqueAllocatedJSIdents(candidates, reserved)
}

func uniqueAllocatedJSIdents(candidates []string, reserved map[string]bool) []string {
	used := make(map[string]bool)
	for id := range reserved {
		used[id] = true
	}
	out := make([]string, len(candidates))
	for i, base := range candidates {
		id := base
		for suffix := 2; used[id]; suffix++ {
			id = fmt.Sprintf("%s%d", base, suffix)
		}
		used[id] = true
		out[i] = id
	}
	return out
}

func generateNodeJSBindings(s *nativeSchema) *nodejsArtifacts {
	addonFile := s.Library + ".node"
	g := &nodeGen{
		s:         s,
		p:         s.CPrefix,
		addonFile: addonFile,
		codecIDs:  map[string]int{},
		usedNames: map[string]bool{},
	}
	for _, sd := range s.Structs {
		g.usedNames[tsTypeIdent(sd.Name)] = true
	}
	for _, ud := range s.Unions {
		g.usedNames[tsTypeIdent(ud.Name)] = true
	}
	for _, hd := range s.Handles {
		g.usedNames[tsTypeIdent(hd.Name)] = true
	}

	for _, rtName := range []string{"LogosError", "GoError", "PanicError", "InvalidHandleError", "WireError", "CancelToken", "Stream"} {
		if !g.usedNames[rtName] {
			g.cjsExports = append(g.cjsExports, rtName)
			g.esmReexport = append(g.esmReexport, rtName)
		}
	}

	for _, op := range s.AllOps {
		if op.FastSym != "" {
			g.emitCFastCallback(op)
		}
	}
	for _, sd := range s.Structs {
		g.emitTSTypeStruct(sd)
	}
	for _, ud := range s.Unions {
		g.emitTSTypeUnion(ud)
	}
	for _, hd := range s.Handles {
		g.emitHandle(hd)
	}
	g.emitTopLevelFuncs()

	return &nodejsArtifacts{
		AddonName:   addonFile,
		NapiShimC:   []byte(g.renderNapiShimC()),
		PackageJSON: []byte(g.renderPackageJSON()),
		IndexJS:     []byte(g.renderIndexJS()),
		IndexMJS:    []byte(g.renderIndexMJS()),
		IndexDTS:    []byte(g.renderIndexDTS()),
	}
}

func (g *nodeGen) tsType(t *bindType, isInput bool) string {
	switch t.Kind {
	case kindBool:
		return "boolean"
	case kindInt8, kindInt16, kindInt32, kindUint8, kindUint16, kindUint32, kindFloat32, kindFloat64:
		return "number"
	case kindInt64, kindInt, kindUint64, kindUint:
		if isInput {
			return "bigint | number"
		}
		return "bigint"
	case kindString:
		return "string"
	case kindBytes:
		return "Uint8Array"
	case kindNonNilPtr:
		return g.tsType(t.Elem, isInput)
	case kindStruct:
		return tsTypeIdent(t.Struct.Name)
	case kindUnion:
		return tsTypeIdent(t.Union.Name)
	case kindHandle:
		hName := tsTypeIdent(t.Handle.Name)
		if t.Nullable {
			if isInput {
				return hName + " | null | undefined"
			}
			return hName + " | null"
		}
		return hName
	case kindSlice:
		if isInput {
			return "ReadonlyArray<" + g.tsType(t.Elem, true) + ">"
		}
		return g.tsType(t.Elem, false) + "[]"
	case kindArray:
		elemTS := g.tsType(t.Elem, isInput)
		if t.Elem.Kind == kindUint8 && isInput {
			return "Uint8Array | ReadonlyArray<number>"
		}
		if t.ArrayLen <= 8 {
			parts := make([]string, t.ArrayLen)
			for i := range t.ArrayLen {
				parts[i] = elemTS
			}
			if isInput {
				return "readonly [" + strings.Join(parts, ", ") + "] | ReadonlyArray<" + elemTS + ">"
			}
			return "[" + strings.Join(parts, ", ") + "]"
		}
		if isInput {
			return "ReadonlyArray<" + elemTS + ">"
		}
		return elemTS + "[]"
	case kindMap:
		kTS := g.tsType(t.MapKey, isInput)
		vTS := g.tsType(t.Elem, isInput)
		if isInput && t.MapKey.Kind == kindString {
			return fmt.Sprintf("ReadonlyMap<string, %s> | Record<string, %s>", vTS, vTS)
		}
		if isInput {
			return fmt.Sprintf("ReadonlyMap<%s, %s>", kTS, vTS)
		}
		return fmt.Sprintf("Map<%s, %s>", kTS, vTS)
	case kindOption:
		if isInput {
			return g.tsType(t.Elem, true) + " | null | undefined"
		}
		return g.tsType(t.Elem, false) + " | null"
	}
	return "unknown"
}

func (g *nodeGen) tsReturnType(op *bindFunc) string {
	if op.Stream != nil {
		return fmt.Sprintf("Stream<%s>", g.tsType(op.Stream.Elem, false))
	}
	switch len(op.Results) {
	case 0:
		return "void"
	case 1:
		return g.tsType(op.Results[0], false)
	default:
		parts := make([]string, len(op.Results))
		for i, rt := range op.Results {
			parts[i] = g.tsType(rt, false)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
}

func (g *nodeGen) emitTSTypeStruct(sd *structDef) {
	stName := tsTypeIdent(sd.Name)
	rawF := make([]string, len(sd.Fields))
	for i, f := range sd.Fields {
		rawF[i] = f.Name
	}
	fNames := uniqueJSIdents(rawF, nil)
	fmt.Fprintf(&g.dtsTypes, "export interface %s {\n", stName)
	for i, f := range sd.Fields {
		optQ := ""
		if f.Type.Kind == kindOption {
			optQ = "?"
		}
		fmt.Fprintf(&g.dtsTypes, "  %s%s: %s;\n", fNames[i], optQ, g.tsType(f.Type, false))
	}
	g.dtsTypes.WriteString("}\n\n")
}

func (g *nodeGen) emitTSTypeUnion(ud *unionDef) {
	uName := tsTypeIdent(ud.Name)
	fmt.Fprintf(&g.dtsTypes, "export type %s =\n", uName)
	for i, v := range ud.Variants {
		semi := ""
		if i == len(ud.Variants)-1 {
			semi = ";"
		}
		fmt.Fprintf(&g.dtsTypes, "  | { tag: %q; value: %s }%s\n", v.Name, g.tsType(v.Type, false), semi)
	}
	g.dtsTypes.WriteByte('\n')
}

func (g *nodeGen) ensureJSCodec(t *bindType) int {
	if t.Kind == kindNonNilPtr {
		return g.ensureJSCodec(t.Elem)
	}
	if id, ok := g.codecIDs[t.Key]; ok {
		return id
	}
	id := len(g.codecIDs)
	g.codecIDs[t.Key] = id

	encBody, decBody := g.jsCodecBodies(t)
	fmt.Fprintf(&g.jsCodecs, "\nfunction _enc%d(w, v) {\n%s\n}\n", id, encBody)
	fmt.Fprintf(&g.jsCodecs, "\nfunction _dec%d(r) {\n%s\n}\n", id, decBody)
	return id
}

func (g *nodeGen) jsCodecBodies(t *bindType) (string, string) {
	switch t.Kind {
	case kindBool:
		return "  w.u8(v ? 1 : 0);", "  return r.bool();"
	case kindInt8:
		return "  w.i8(v);", "  return r.i8();"
	case kindUint8:
		return "  w.u8(v);", "  return r.u8();"
	case kindInt16:
		return "  w.i16(v);", "  return r.i16();"
	case kindUint16:
		return "  w.u16(v);", "  return r.u16();"
	case kindInt32:
		return "  w.i32(v);", "  return r.i32();"
	case kindUint32:
		return "  w.u32(v);", "  return r.u32();"
	case kindInt64, kindInt:
		return "  w.i64(v);", "  return r.i64();"
	case kindUint64, kindUint:
		return "  w.u64(v);", "  return r.u64();"
	case kindFloat32:
		return "  w.f32(v);", "  return r.f32();"
	case kindFloat64:
		return "  w.f64(v);", "  return r.f64();"
	case kindString:
		return "  w.str(v);", "  return r.str();"
	case kindBytes:
		return "  w.bytes(v);", "  return r.bytes();"
	case kindHandle:
		hName := tsTypeIdent(t.Handle.Name)
		if t.Nullable {
			return "  w.u64(v == null ? 0n : v.rawId);",
				fmt.Sprintf("  const id = r.u64();\n  return id === 0n ? null : %s._fromRaw(id);", hName)
		}
		return "  if (v == null || v.rawId === 0n) throw new InvalidHandleError('invalid or closed handle');\n  w.u64(v.rawId);",
			fmt.Sprintf("  const id = r.u64();\n  if (id === 0n) throw new WireError('unexpected zero handle id');\n  return %s._fromRaw(id);", hName)
	case kindSlice:
		switch t.Elem.Kind {
		case kindBool:
			return "  w.boolSlice(v);", "  return r.boolSlice();"
		case kindInt8:
			return "  w.i8Slice(v);", "  return r.i8Slice();"
		case kindUint8:
			return "  w.u8Slice(v);", "  return r.u8Slice();"
		case kindInt16:
			return "  w.i16Slice(v);", "  return r.i16Slice();"
		case kindUint16:
			return "  w.u16Slice(v);", "  return r.u16Slice();"
		case kindInt32:
			return "  w.i32Slice(v);", "  return r.i32Slice();"
		case kindUint32:
			return "  w.u32Slice(v);", "  return r.u32Slice();"
		case kindInt64, kindInt:
			return "  w.i64Slice(v);", "  return r.i64Slice();"
		case kindUint64, kindUint:
			return "  w.u64Slice(v);", "  return r.u64Slice();"
		case kindFloat32:
			return "  w.f32Slice(v);", "  return r.f32Slice();"
		case kindFloat64:
			return "  w.f64Slice(v);", "  return r.f64Slice();"
		}
		eid := g.ensureJSCodec(t.Elem)
		enc := fmt.Sprintf("  w.count(v.length);\n  for (let i = 0; i < v.length; i++) _enc%d(w, v[i]);", eid)
		dec := fmt.Sprintf("  const n = r.count(%d);\n  const out = new Array(n);\n  for (let i = 0; i < n; i++) out[i] = _dec%d(r);\n  return out;",
			minWireSize(t.Elem), eid)
		return enc, dec
	case kindArray:
		if t.Elem.Kind == kindUint8 {
			enc := fmt.Sprintf("  if (v.length !== %d) throw new WireError('expected array of length %d');\n  for (let i = 0; i < %d; i++) w.u8(v[i]);",
				t.ArrayLen, t.ArrayLen, t.ArrayLen)
			dec := fmt.Sprintf("  const out = new Array(%d);\n  for (let i = 0; i < %d; i++) out[i] = r.u8();\n  return out;",
				t.ArrayLen, t.ArrayLen)
			return enc, dec
		}
		eid := g.ensureJSCodec(t.Elem)
		enc := fmt.Sprintf("  if (v.length !== %d) throw new WireError('expected array of length %d');\n  for (let i = 0; i < %d; i++) _enc%d(w, v[i]);",
			t.ArrayLen, t.ArrayLen, t.ArrayLen, eid)
		dec := fmt.Sprintf("  const out = new Array(%d);\n  for (let i = 0; i < %d; i++) out[i] = _dec%d(r);\n  return out;",
			t.ArrayLen, t.ArrayLen, eid)
		return enc, dec
	case kindMap:
		kid := g.ensureJSCodec(t.MapKey)
		vid := g.ensureJSCodec(t.Elem)
		enc := fmt.Sprintf("  const entries = v instanceof Map ? Array.from(v.entries()) : Object.entries(v);\n  w.count(entries.length);\n  for (let i = 0; i < entries.length; i++) {\n    _enc%d(w, entries[i][0]);\n    _enc%d(w, entries[i][1]);\n  }", kid, vid)
		dec := fmt.Sprintf("  const n = r.count(%d);\n  const out = new Map();\n  for (let i = 0; i < n; i++) {\n    const k = _dec%d(r);\n    out.set(k, _dec%d(r));\n  }\n  return out;", minWireSize(t.MapKey)+minWireSize(t.Elem), kid, vid)
		return enc, dec
	case kindOption:
		eid := g.ensureJSCodec(t.Elem)
		enc := fmt.Sprintf("  if (v === null || v === undefined) {\n    w.u8(0);\n  } else {\n    w.u8(1);\n    _enc%d(w, v);\n  }", eid)
		dec := fmt.Sprintf("  const tag = r.u8();\n  if (tag === 0) return null;\n  if (tag !== 1) throw new WireError('invalid option tag');\n  return _dec%d(r);", eid)
		return enc, dec
	case kindStruct:
		if len(t.Struct.Fields) == 0 {
			return "  void w; void v;", "  void r; return {};"
		}
		rawF := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawF[i] = f.Name
		}
		fNames := uniqueJSIdents(rawF, nil)
		var enc, dec strings.Builder
		dec.WriteString("  return {\n")
		for i, f := range t.Struct.Fields {
			fid := g.ensureJSCodec(f.Type)
			fmt.Fprintf(&enc, "  _enc%d(w, v.%s);\n", fid, fNames[i])
			fmt.Fprintf(&dec, "    %s: _dec%d(r),\n", fNames[i], fid)
		}
		dec.WriteString("  };")
		return strings.TrimSuffix(enc.String(), "\n"), dec.String()
	case kindUnion:
		uName := tsTypeIdent(t.Union.Name)
		var enc, dec strings.Builder
		enc.WriteString("  if (v == null || typeof v !== 'object') throw new WireError('invalid union value');\n  switch (v.tag) {\n")
		dec.WriteString("  const tag = r.u32();\n  switch (tag) {\n")
		for i, v := range t.Union.Variants {
			vid := g.ensureJSCodec(v.Type)
			fmt.Fprintf(&enc, "    case %q:\n      w.u32(%d);\n      _enc%d(w, v.value);\n      return;\n", v.Name, i+1, vid)
			fmt.Fprintf(&dec, "    case %d:\n      return { tag: %q, value: _dec%d(r) };\n", i+1, v.Name, vid)
		}
		fmt.Fprintf(&enc, "    default:\n      throw new WireError('unexpected %s tag: ' + String(v.tag));\n  }", uName)
		fmt.Fprintf(&dec, "    default:\n      throw new WireError('unknown %s tag: ' + String(tag));\n  }", uName)
		return enc.String(), dec.String()
	}
	return "  throw new WireError('unsupported type');", "  throw new WireError('unsupported type');"
}

func (g *nodeGen) fastCType(t *bindType) string {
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

func (g *nodeGen) emitCFastCallback(op *bindFunc) {
	var extParams []string
	var callArgs []string
	argCount := len(op.Params)
	if op.Recv != nil {
		argCount++
	}
	cbName := fmt.Sprintf("logos_napi_fast_%d", op.OpID)
	propName := fmt.Sprintf("fast_%d", op.OpID)

	var body strings.Builder
	fmt.Fprintf(&body, "\nstatic napi_value %s(napi_env env, napi_callback_info info) {\n", cbName)
	if argCount > 0 {
		fmt.Fprintf(&body, "\tsize_t argc = %d;\n\tnapi_value argv[%d];\n\tnapi_get_cb_info(env, info, &argc, argv, NULL, NULL);\n\tif (argc < %d) {\n\t\tlogos_throw_status(env, 4, \"missing fast-path arguments\", 27);\n\t\treturn NULL;\n\t}\n",
			argCount, argCount, argCount)
	}
	argIdx := 0
	if op.Recv != nil {
		extParams = append(extParams, "uint64_t")
		callArgs = append(callArgs, "recv_id")
		fmt.Fprintf(&body, "\tuint64_t recv_id = 0;\n\tif (!logos_get_u64(env, argv[%d], &recv_id)) {\n\t\tlogos_throw_status(env, 3, \"invalid receiver handle\", 23);\n\t\treturn NULL;\n\t}\n", argIdx)
		argIdx++
	}
	for i, p := range op.Params {
		ct := g.fastCType(p.Type)
		extParams = append(extParams, ct)
		cVar := fmt.Sprintf("a%d", i)
		callArgs = append(callArgs, cVar)
		switch p.Type.Kind {
		case kindBool:
			fmt.Fprintf(&body, "\tbool b%d = false;\n\tif (napi_get_value_bool(env, argv[%d], &b%d) != napi_ok) { logos_throw_status(env, 4, \"expected boolean\", 16); return NULL; }\n\tuint8_t %s = b%d ? 1u : 0u;\n", i, argIdx, i, cVar, i)
		case kindInt8, kindInt16, kindInt32:
			fmt.Fprintf(&body, "\tint32_t tmp%d = 0;\n\tif (napi_get_value_int32(env, argv[%d], &tmp%d) != napi_ok) { logos_throw_status(env, 4, \"expected integer\", 16); return NULL; }\n\t%s %s = (%s)tmp%d;\n", i, argIdx, i, ct, cVar, ct, i)
		case kindUint8, kindUint16, kindUint32:
			fmt.Fprintf(&body, "\tuint32_t tmp%d = 0;\n\tif (napi_get_value_uint32(env, argv[%d], &tmp%d) != napi_ok) { logos_throw_status(env, 4, \"expected unsigned integer\", 25); return NULL; }\n\t%s %s = (%s)tmp%d;\n", i, argIdx, i, ct, cVar, ct, i)
		case kindInt64, kindInt:
			fmt.Fprintf(&body, "\tint64_t %s = 0;\n\tif (!logos_get_i64(env, argv[%d], &%s)) { logos_throw_status(env, 4, \"expected bigint or safe integer\", 31); return NULL; }\n", cVar, argIdx, cVar)
		case kindUint64, kindUint, kindHandle:
			fmt.Fprintf(&body, "\tuint64_t %s = 0;\n\tif (!logos_get_u64(env, argv[%d], &%s)) { logos_throw_status(env, 4, \"expected unsigned bigint or handle\", 34); return NULL; }\n", cVar, argIdx, cVar)
		case kindFloat32:
			fmt.Fprintf(&body, "\tdouble tmp%d = 0;\n\tif (napi_get_value_double(env, argv[%d], &tmp%d) != napi_ok) { logos_throw_status(env, 4, \"expected number\", 15); return NULL; }\n\tfloat %s = (float)tmp%d;\n", i, argIdx, i, cVar, i)
		case kindFloat64:
			fmt.Fprintf(&body, "\tdouble %s = 0;\n\tif (napi_get_value_double(env, argv[%d], &%s) != napi_ok) { logos_throw_status(env, 4, \"expected number\", 15); return NULL; }\n", cVar, argIdx, cVar)
		}
		argIdx++
	}
	if len(op.Results) == 1 {
		rt := op.Results[0]
		ct := g.fastCType(rt)
		extParams = append(extParams, ct+"*")
		callArgs = append(callArgs, "&fast_out")
		fmt.Fprintf(&body, "\t%s fast_out = 0;\n", ct)
	}
	extParams = append(extParams, "char**", "size_t*")
	callArgs = append(callArgs, "&emsg", "&elen")
	fmt.Fprintf(&g.cExtProtos, "extern int32_t %s(%s);\n", op.FastSym, strings.Join(extParams, ", "))

	fmt.Fprintf(&body, "\tchar* emsg = NULL;\n\tsize_t elen = 0;\n\tint32_t st = %s(%s);\n", op.FastSym, strings.Join(callArgs, ", "))
	fmt.Fprintf(&body, "\tif (st != 0) {\n\t\tlogos_throw_owned(env, st, emsg, elen);\n\t\treturn NULL;\n\t}\n")
	if len(op.Results) == 0 {
		body.WriteString("\tnapi_value out = NULL;\n\tnapi_get_undefined(env, &out);\n\treturn out;\n}\n")
	} else {
		rt := op.Results[0]
		body.WriteString("\tnapi_value out = NULL;\n")
		switch rt.Kind {
		case kindBool:
			body.WriteString("\tnapi_get_boolean(env, fast_out != 0u, &out);\n")
		case kindInt8, kindInt16, kindInt32:
			body.WriteString("\tnapi_create_int32(env, (int32_t)fast_out, &out);\n")
		case kindUint8, kindUint16, kindUint32:
			body.WriteString("\tnapi_create_uint32(env, (uint32_t)fast_out, &out);\n")
		case kindInt64, kindInt:
			body.WriteString("\tnapi_create_bigint_int64(env, (int64_t)fast_out, &out);\n")
		case kindUint64, kindUint, kindHandle:
			body.WriteString("\tnapi_create_bigint_uint64(env, (uint64_t)fast_out, &out);\n")
		case kindFloat32, kindFloat64:
			body.WriteString("\tnapi_create_double(env, (double)fast_out, &out);\n")
		}
		body.WriteString("\treturn out;\n}\n")
	}
	g.cFastFns.WriteString(body.String())
	fmt.Fprintf(&g.cPropDescs, "\t{%q, NULL, %s, NULL, NULL, NULL, 0, NULL},\n", propName, cbName)
}

func (g *nodeGen) emitHandle(hd *handleDef) {
	hName := tsTypeIdent(hd.Name)
	g.cjsExports = append(g.cjsExports, hName)
	g.esmReexport = append(g.esmReexport, hName)

	reserved := map[string]bool{
		"constructor": true,
		"then":        true,
		"rawId":       true,
		"isOpen":      true,
		"close":       true,
		"_fromRaw":    true,
	}
	rawM := make([]string, len(hd.Methods))
	for i, m := range hd.Methods {
		rawM[i] = m.Name
	}
	mNames := uniqueJSIdents(rawM, reserved)

	fmt.Fprintf(&g.jsApi, `class %s {
  constructor(rawId, _internalTag) {
    if (_internalTag !== _HANDLE_TAG) {
      throw new TypeError("Handles cannot be constructed directly");
    }
    this._id = BigInt(rawId);
    if (this._id !== 0n) {
      _handleRegistry.register(this, { id: this._id, typeId: %d }, this);
    }
  }

  static _fromRaw(rawId) {
    return new %s(rawId, _HANDLE_TAG);
  }

  get rawId() {
    return this._id;
  }

  get isOpen() {
    return this._id !== 0n;
  }

  close() {
    const cur = this._id;
    this._id = 0n;
    _handleRegistry.unregister(this);
    _wrapSync(() => _addon.handleRelease(cur, %d));
  }

  [Symbol.dispose]() {
    if (this._id !== 0n) {
      this.close();
    }
  }
`, hName, hd.TypeID, hName, hd.TypeID)

	fmt.Fprintf(&g.dtsApi, `export declare class %s {
  readonly rawId: bigint;
  readonly isOpen: boolean;
  close(): void;
  [Symbol.dispose](): void;
`, hName)

	asyncCandidates := make([]string, len(mNames))
	methodScope := make(map[string]bool, len(mNames))
	for i, name := range mNames {
		methodScope[name] = true
		asyncCandidates[i] = name + "Async"
	}
	asyncNames := uniqueAllocatedJSIdents(asyncCandidates, methodScope)
	for i, m := range hd.Methods {
		g.emitJSCallable(&g.jsApi, &g.dtsApi, m, mNames[i], asyncNames[i], true)
	}

	g.jsApi.WriteString("}\n\n")
	g.dtsApi.WriteString("}\n\n")
}

func (g *nodeGen) emitTopLevelFuncs() {
	rawF := make([]string, len(g.s.Funcs))
	for i, fn := range g.s.Funcs {
		rawF[i] = fn.Name
	}
	fNames := uniqueJSIdents(rawF, nil)
	asyncCandidates := make([]string, len(fNames))
	functionScope := make(map[string]bool, len(fNames))
	for i, name := range fNames {
		functionScope[name] = true
		asyncCandidates[i] = name + "Async"
	}
	asyncNames := uniqueAllocatedJSIdents(asyncCandidates, functionScope)
	for i, fn := range g.s.Funcs {
		g.cjsExports = append(g.cjsExports, fNames[i])
		g.esmReexport = append(g.esmReexport, fNames[i])
		if fn.Stream == nil {
			g.cjsExports = append(g.cjsExports, asyncNames[i])
			g.esmReexport = append(g.esmReexport, asyncNames[i])
		}
		g.emitJSCallable(&g.jsApi, &g.dtsApi, fn, fNames[i], asyncNames[i], false)
	}
}

func (g *nodeGen) emitJSCallable(jsDst, dtsDst *strings.Builder, op *bindFunc, fnName, asyncName string, isMethod bool) {
	rawP := make([]string, len(op.Params))
	for i, p := range op.Params {
		rawP[i] = p.Name
	}
	paramReserved := map[string]bool{"options": true, "w": true, "r": true, "tok": true, "outBuf": true, "hid": true, "res": true}
	for i := range op.Results {
		paramReserved[fmt.Sprintf("res%d", i)] = true
	}
	pNames := uniqueJSIdents(rawP, paramReserved)

	var jsParams []string
	var tsParams []string
	for i, p := range op.Params {
		jsParams = append(jsParams, pNames[i])
		tsParams = append(tsParams, fmt.Sprintf("%s: %s", pNames[i], g.tsType(p.Type, true)))
	}
	if op.WithContext {
		jsParams = append(jsParams, "options")
		tsParams = append(tsParams, "options?: CallOptions")
	}

	ind := ""
	declPrefix := "function "
	dtsPrefix := "export declare function "
	if isMethod {
		ind = "  "
		declPrefix = ""
		dtsPrefix = "  "
	}

	retTS := g.tsReturnType(op)
	fmt.Fprintf(dtsDst, "%s%s(%s): %s;\n", dtsPrefix, fnName, strings.Join(tsParams, ", "), retTS)
	if op.Stream == nil {
		fmt.Fprintf(dtsDst, "%s%s(%s): Promise<%s>;\n", dtsPrefix, asyncName, strings.Join(tsParams, ", "), retTS)
	}

	// Ensure wire codecs exist for every parameter & result (also used by *Async on fast-path functions!).
	for _, p := range op.Params {
		g.ensureJSCodec(p.Type)
	}
	for _, r := range op.Results {
		g.ensureJSCodec(r)
	}
	if op.Stream != nil {
		g.ensureJSCodec(op.Stream.Elem)
	}

	// Emit synchronous function / method (or stream starter).
	fmt.Fprintf(jsDst, "\n%s%s%s(%s) {\n", ind, declPrefix, fnName, strings.Join(jsParams, ", "))
	if op.FastSym != "" {
		var fastArgs []string
		if op.Recv != nil {
			fastArgs = append(fastArgs, "this._id")
		}
		for i, p := range op.Params {
			if p.Type.Kind == kindHandle {
				if p.Type.Nullable {
					fastArgs = append(fastArgs, fmt.Sprintf("(%s == null ? 0n : %s.rawId)", pNames[i], pNames[i]))
				} else {
					fmt.Fprintf(jsDst, "%s  if (%s == null || %s.rawId === 0n) throw new InvalidHandleError('invalid or closed handle');\n", ind, pNames[i], pNames[i])
					fastArgs = append(fastArgs, pNames[i]+".rawId")
				}
			} else {
				fastArgs = append(fastArgs, pNames[i])
			}
		}
		callExpr := fmt.Sprintf("_wrapSync(() => _addon.fast_%d(%s))", op.OpID, strings.Join(fastArgs, ", "))
		if len(op.Results) == 1 && op.Results[0].Kind == kindHandle {
			rt := op.Results[0]
			hName := tsTypeIdent(rt.Handle.Name)
			fmt.Fprintf(jsDst, "%s  const hid = %s;\n", ind, callExpr)
			if rt.Nullable {
				fmt.Fprintf(jsDst, "%s  return hid === 0n ? null : %s._fromRaw(hid);\n", ind, hName)
			} else {
				fmt.Fprintf(jsDst, "%s  return %s._fromRaw(hid);\n", ind, hName)
			}
		} else if len(op.Results) == 0 {
			fmt.Fprintf(jsDst, "%s  %s;\n", ind, callExpr)
		} else {
			fmt.Fprintf(jsDst, "%s  return %s;\n", ind, callExpr)
		}
	} else if op.Stream != nil {
		g.emitJSWireEncode(jsDst, op, pNames, ind+"  ")
		ecid := g.ensureJSCodec(op.Stream.Elem)
		if op.WithContext {
			fmt.Fprintf(jsDst, "%s  return _openStream(%d, w.finish(), _dec%d, options);\n", ind, op.OpID, ecid)
		} else {
			fmt.Fprintf(jsDst, "%s  return _openStream(%d, w.finish(), _dec%d, undefined);\n", ind, op.OpID, ecid)
		}
	} else {
		g.emitJSWireEncode(jsDst, op, pNames, ind+"  ")
		tokExpr := "0n"
		if op.WithContext {
			tokExpr = "_resolveSyncToken(options)"
		}
		fmt.Fprintf(jsDst, "%s  const outBuf = _wrapSync(() => _addon.callSync(%d, %s, w.finish()));\n", ind, op.OpID, tokExpr)
		g.emitJSWireDecode(jsDst, op, ind+"  ")
	}
	fmt.Fprintf(jsDst, "%s}\n", ind)

	// Emit non-blocking libuv Promise (*Async) function / method for all non-stream operations.
	if op.Stream == nil {
		asyncPrefix := "async function "
		if isMethod {
			asyncPrefix = "async "
		}
		fmt.Fprintf(jsDst, "\n%s%s%s(%s) {\n", ind, asyncPrefix, asyncName, strings.Join(jsParams, ", "))
		g.emitJSWireEncode(jsDst, op, pNames, ind+"  ")
		optArg := "undefined"
		if op.WithContext {
			optArg = "options"
		}
		fmt.Fprintf(jsDst, "%s  const outBuf = await _invokeAsync(%d, w.finish(), %s);\n", ind, op.OpID, optArg)
		g.emitJSWireDecode(jsDst, op, ind+"  ")
		fmt.Fprintf(jsDst, "%s}\n", ind)
	}
}

func (g *nodeGen) emitJSWireEncode(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	fmt.Fprintf(dst, "%sconst w = new _WireWriter();\n", ind)
	if op.Recv != nil {
		fmt.Fprintf(dst, "%sw.u64(this._id);\n", ind)
	}
	for i, p := range op.Params {
		cid := g.ensureJSCodec(p.Type)
		fmt.Fprintf(dst, "%s_enc%d(w, %s);\n", ind, cid, pNames[i])
	}
}

func (g *nodeGen) emitJSWireDecode(dst *strings.Builder, op *bindFunc, ind string) {
	if len(op.Results) == 0 {
		fmt.Fprintf(dst, "%svoid outBuf;\n", ind)
		return
	}
	fmt.Fprintf(dst, "%sconst r = new _WireReader(outBuf);\n", ind)
	if len(op.Results) == 1 {
		rcid := g.ensureJSCodec(op.Results[0])
		fmt.Fprintf(dst, "%sconst res = _dec%d(r);\n%sr.ensureEnd();\n%sreturn res;\n", ind, rcid, ind, ind)
		return
	}
	var vars []string
	for i, rt := range op.Results {
		rcid := g.ensureJSCodec(rt)
		v := fmt.Sprintf("res%d", i)
		vars = append(vars, v)
		fmt.Fprintf(dst, "%sconst %s = _dec%d(r);\n", ind, v, rcid)
	}
	fmt.Fprintf(dst, "%sr.ensureEnd();\n%sreturn [%s];\n", ind, ind, strings.Join(vars, ", "))
}

func (g *nodeGen) renderPackageJSON() string {
	pkgName := strings.ReplaceAll(g.p, "_", "-")
	return fmt.Sprintf(`{
  "name": %q,
  "version": "0.1.0",
  "description": %q,
  "_logosBindGenerated": true,
  "main": "./index.js",
  "module": "./index.mjs",
  "types": "./index.d.ts",
  "exports": {
    ".": {
      "types": "./index.d.ts",
      "import": "./index.mjs",
      "require": "./index.js"
    }
  },
  "engines": {
    "node": ">=18.0.0"
  }
}
`, pkgName, "LoGOs Node.js N-API bindings for "+g.s.ImportPath)
}

func (g *nodeGen) renderIndexMJS() string {
	var b strings.Builder
	b.WriteString("// Code generated by logos bind. DO NOT EDIT.\nimport cjs from \"./index.js\";\n\nexport const {\n")
	for _, name := range g.esmReexport {
		fmt.Fprintf(&b, "  %s,\n", name)
	}
	b.WriteString("} = cjs;\nexport default cjs;\n")
	return b.String()
}

func (g *nodeGen) renderIndexDTS() string {
	var b strings.Builder
	b.WriteString(`// Code generated by logos bind. DO NOT EDIT.

export declare class LogosError extends Error {
  readonly code: number;
  constructor(code: number, message: string);
}
export declare class GoError extends LogosError {}
export declare class PanicError extends LogosError {}
export declare class InvalidHandleError extends LogosError {}
export declare class WireError extends LogosError {}

export declare class CancelToken {
  constructor();
  readonly rawId: bigint;
  cancel(): void;
  close(): void;
  [Symbol.dispose](): void;
}

export interface CallOptions {
  signal?: AbortSignal;
  token?: CancelToken;
}

export declare class Stream<T> implements Iterable<T>, AsyncIterable<T> {
  close(): void;
  [Symbol.dispose](): void;
  [Symbol.iterator](): Iterator<T>;
  [Symbol.asyncIterator](): AsyncIterator<T>;
}

`)
	if g.dtsTypes.Len() > 0 {
		b.WriteString(g.dtsTypes.String())
	}
	b.WriteString(g.dtsApi.String())
	return b.String()
}

func (g *nodeGen) renderIndexJS() string {
	var b strings.Builder
	b.WriteString(`// Code generated by logos bind. DO NOT EDIT.
"use strict";

const path = require("node:path");

if (!Symbol.dispose) {
  Symbol.dispose = Symbol.for("nodejs.dispose");
}

const _addonPath = process.env.__ENV_VAR__ || path.join(__dirname, __ADDON_FILE__);
const _addon = require(_addonPath);
const _TEXT_ENC = new TextEncoder();
const _TEXT_DEC = new TextDecoder("utf-8", { fatal: true });
const _HANDLE_TAG = Symbol("logos.handle");

class LogosError extends Error {
  constructor(code, message) {
    super(message);
    this.name = this.constructor.name;
    this.code = code;
  }
}
class GoError extends LogosError {
  constructor(message) { super(1, message); }
}
class PanicError extends LogosError {
  constructor(message) { super(2, message); }
}
class InvalidHandleError extends LogosError {
  constructor(message) { super(3, message); }
}
class WireError extends LogosError {
  constructor(message) { super(4, message); }
}

function _mapError(err) {
  if (err instanceof LogosError) return err;
  const code = err && typeof err.logosCode === "number" ? err.logosCode : 0;
  const msg = err && typeof err.message === "string" ? err.message : String(err);
  if (code === 1) return new GoError(msg);
  if (code === 2) return new PanicError(msg);
  if (code === 3) return new InvalidHandleError(msg);
  if (code === 4) return new WireError(msg);
  return err;
}

function _wrapSync(fn) {
  try {
    return fn();
  } catch (err) {
    throw _mapError(err);
  }
}

const _handleRegistry = new FinalizationRegistry(({ id, typeId }) => {
  try {
    _addon.handleRelease(id, typeId);
  } catch (_) {}
});

const _tokenRegistry = new FinalizationRegistry((id) => {
  try {
    _addon.tokenClose(id);
  } catch (_) {}
});

const _streamRegistry = new FinalizationRegistry((id) => {
  try {
    _addon.streamClose(id);
  } catch (_) {}
});

class CancelToken {
  constructor() {
    this._id = _addon.tokenNew();
    _tokenRegistry.register(this, this._id, this);
  }
  get rawId() { return this._id; }
  cancel() {
    if (this._id !== 0n) _addon.tokenCancel(this._id);
  }
  close() {
    const cur = this._id;
    this._id = 0n;
    _tokenRegistry.unregister(this);
    if (cur !== 0n) _addon.tokenClose(cur);
  }
  [Symbol.dispose]() { this.close(); }
}

function _resolveSyncToken(options) {
  if (!options) return 0n;
  if (options.signal) {
    if (!options.signal.aborted) {
      throw new TypeError("AbortSignal cannot cancel a synchronous call; use the async binding");
    }
    const tok = new CancelToken();
    tok.cancel();
    return tok.rawId;
  }
  return options.token ? options.token.rawId : 0n;
}

async function _invokeAsync(op, payload, options) {
  let ownTok = null;
  let activeTok = options && options.token ? options.token : null;
  const signal = options && options.signal ? options.signal : null;
  let onAbort = null;

  if (signal) {
    if (!activeTok) {
      ownTok = new CancelToken();
      activeTok = ownTok;
    }
    if (signal.aborted) {
      activeTok.cancel();
    } else {
      onAbort = () => activeTok.cancel();
      signal.addEventListener("abort", onAbort, { once: true });
    }
  }
  const tokId = activeTok ? activeTok.rawId : 0n;
  try {
    return await _addon.callAsync(op, tokId, payload);
  } catch (err) {
    throw _mapError(err);
  } finally {
    if (signal && onAbort) {
      signal.removeEventListener("abort", onAbort);
    }
    if (ownTok) {
      ownTok.close();
    }
  }
}

class Stream {
  constructor(streamId, dec, ownTok, signal, onAbort) {
    this._id = streamId;
    this._dec = dec;
    this._ownTok = ownTok;
    this._signal = signal;
    this._onAbort = onAbort;
    if (streamId !== 0n) {
      _streamRegistry.register(this, streamId, this);
    }
  }

  _cleanupToken() {
    if (this._signal && this._onAbort) {
      this._signal.removeEventListener("abort", this._onAbort);
      this._onAbort = null;
    }
    if (this._ownTok) {
      this._ownTok.close();
      this._ownTok = null;
    }
  }

  close() {
    const sid = this._id;
    this._id = 0n;
    _streamRegistry.unregister(this);
    if (sid !== 0n) {
      _addon.streamClose(sid);
    }
    this._cleanupToken();
  }

  [Symbol.dispose]() {
    this.close();
  }

  *[Symbol.iterator]() {
    try {
      while (this._id !== 0n) {
        const buf = _wrapSync(() => _addon.streamNextSync(this._id));
        if (buf === null) {
          this._id = 0n;
          _streamRegistry.unregister(this);
          return;
        }
        const r = new _WireReader(buf);
        const item = this._dec(r);
        r.ensureEnd();
        yield item;
      }
    } finally {
      this.close();
    }
  }

  async *[Symbol.asyncIterator]() {
    try {
      while (this._id !== 0n) {
        let buf;
        try {
          buf = await _addon.streamNextAsync(this._id);
        } catch (err) {
          this._id = 0n;
          _streamRegistry.unregister(this);
          throw _mapError(err);
        }
        if (buf === null) {
          this._id = 0n;
          _streamRegistry.unregister(this);
          return;
        }
        const r = new _WireReader(buf);
        const item = this._dec(r);
        r.ensureEnd();
        yield item;
      }
    } finally {
      this.close();
    }
  }
}

function _openStream(op, payload, dec, options) {
  let ownTok = null;
  let activeTok = options && options.token ? options.token : null;
  const signal = options && options.signal ? options.signal : null;
  let onAbort = null;

  if (signal) {
    if (!activeTok) {
      ownTok = new CancelToken();
      activeTok = ownTok;
    }
    if (signal.aborted) {
      activeTok.cancel();
    } else {
      onAbort = () => activeTok.cancel();
      signal.addEventListener("abort", onAbort, { once: true });
    }
  }
  const tokId = activeTok ? activeTok.rawId : 0n;
  try {
    const outBuf = _wrapSync(() => _addon.callSync(op, tokId, payload));
    const r = new _WireReader(outBuf);
    const sid = r.u64();
    r.ensureEnd();
    return new Stream(sid, dec, ownTok, signal, onAbort);
  } catch (err) {
    if (signal && onAbort) signal.removeEventListener("abort", onAbort);
    if (ownTok) ownTok.close();
    throw err;
  }
}

class _WireWriter {
  constructor() {
    this._buf = new Uint8Array(256);
    this._view = new DataView(this._buf.buffer);
    this._len = 0;
  }
  _ensure(extra) {
    const need = this._len + extra;
    if (need <= this._buf.length) return;
    let cap = this._buf.length * 2;
    while (cap < need) cap *= 2;
    const next = new Uint8Array(cap);
    next.set(this._buf.subarray(0, this._len));
    this._buf = next;
    this._view = new DataView(next.buffer);
  }
  finish() {
    return this._buf.subarray(0, this._len);
  }
  u8(v) {
    this._ensure(1);
    this._buf[this._len++] = v & 0xff;
  }
  i8(v) {
    this._ensure(1);
    this._view.setInt8(this._len, v);
    this._len += 1;
  }
  u16(v) {
    this._ensure(2);
    this._view.setUint16(this._len, v, true);
    this._len += 2;
  }
  i16(v) {
    this._ensure(2);
    this._view.setInt16(this._len, v, true);
    this._len += 2;
  }
  u32(v) {
    this._ensure(4);
    this._view.setUint32(this._len, v >>> 0, true);
    this._len += 4;
  }
  i32(v) {
    this._ensure(4);
    this._view.setInt32(this._len, v | 0, true);
    this._len += 4;
  }
  u64(v) {
    this._ensure(8);
    this._view.setBigUint64(this._len, BigInt(v), true);
    this._len += 8;
  }
  i64(v) {
    this._ensure(8);
    this._view.setBigInt64(this._len, BigInt(v), true);
    this._len += 8;
  }
  f32(v) {
    this._ensure(4);
    this._view.setFloat32(this._len, v, true);
    this._len += 4;
  }
  f64(v) {
    this._ensure(8);
    this._view.setFloat64(this._len, v, true);
    this._len += 8;
  }
  count(n) {
    if (n < 0 || n > 0x7fffffff) throw new WireError("collection length out of range");
    this.u32(n);
  }
  str(s) {
    const raw = _TEXT_ENC.encode(String(s));
    this.count(raw.length);
    this._ensure(raw.length);
    this._buf.set(raw, this._len);
    this._len += raw.length;
  }
  bytes(b) {
    const u8 = b instanceof Uint8Array ? b : Uint8Array.from(b);
    this.count(u8.byteLength);
    this._ensure(u8.byteLength);
    this._buf.set(u8, this._len);
    this._len += u8.byteLength;
  }
  boolSlice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n);
    const buf = this._buf;
    let off = this._len;
    for (let i = 0; i < n; i++) buf[off++] = v[i] ? 1 : 0;
    this._len = off;
  }
  u8Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n);
    if (v instanceof Uint8Array) {
      this._buf.set(v, this._len);
      this._len += n;
      return;
    }
    const buf = this._buf;
    let off = this._len;
    for (let i = 0; i < n; i++) buf[off++] = v[i] & 0xff;
    this._len = off;
  }
  i8Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n);
    const buf = this._buf;
    let off = this._len;
    for (let i = 0; i < n; i++) buf[off++] = v[i] & 0xff;
    this._len = off;
  }
  u16Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 2);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) { view.setUint16(off, v[i], true); off += 2; }
    this._len = off;
  }
  i16Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 2);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) { view.setInt16(off, v[i], true); off += 2; }
    this._len = off;
  }
  u32Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 4);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) { view.setUint32(off, v[i] >>> 0, true); off += 4; }
    this._len = off;
  }
  i32Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 4);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) { view.setInt32(off, v[i] | 0, true); off += 4; }
    this._len = off;
  }
  u64Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 8);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) {
      const x = v[i];
      view.setBigUint64(off, typeof x === "bigint" ? x : BigInt(x), true);
      off += 8;
    }
    this._len = off;
  }
  i64Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 8);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) {
      const x = v[i];
      view.setBigInt64(off, typeof x === "bigint" ? x : BigInt(x), true);
      off += 8;
    }
    this._len = off;
  }
  f32Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 4);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) { view.setFloat32(off, v[i], true); off += 4; }
    this._len = off;
  }
  f64Slice(v) {
    const n = v.length;
    this.count(n);
    if (n === 0) return;
    this._ensure(n * 8);
    const view = this._view;
    let off = this._len;
    for (let i = 0; i < n; i++) { view.setFloat64(off, v[i], true); off += 8; }
    this._len = off;
  }
}

class _WireReader {
  constructor(buf) {
    this._u8 = new Uint8Array(buf.buffer, buf.byteOffset, buf.byteLength);
    this._view = new DataView(buf.buffer, buf.byteOffset, buf.byteLength);
    this._off = 0;
  }
  ensureEnd() {
    if (this._off !== this._u8.byteLength) throw new WireError("trailing bytes in wire payload");
  }
  take(n) {
    if (this._off + n > this._u8.byteLength) throw new WireError("truncated wire payload");
    const s = this._u8.subarray(this._off, this._off + n);
    this._off += n;
    return s;
  }
  u8() {
    if (this._off + 1 > this._u8.byteLength) throw new WireError("truncated u8");
    return this._u8[this._off++];
  }
  bool() {
    const b = this.u8();
    if (b > 1) throw new WireError("invalid bool byte");
    return b === 1;
  }
  i8() {
    if (this._off + 1 > this._u8.byteLength) throw new WireError("truncated i8");
    const v = this._view.getInt8(this._off);
    this._off += 1;
    return v;
  }
  u16() {
    if (this._off + 2 > this._u8.byteLength) throw new WireError("truncated u16");
    const v = this._view.getUint16(this._off, true);
    this._off += 2;
    return v;
  }
  i16() {
    if (this._off + 2 > this._u8.byteLength) throw new WireError("truncated i16");
    const v = this._view.getInt16(this._off, true);
    this._off += 2;
    return v;
  }
  u32() {
    if (this._off + 4 > this._u8.byteLength) throw new WireError("truncated u32");
    const v = this._view.getUint32(this._off, true);
    this._off += 4;
    return v;
  }
  i32() {
    if (this._off + 4 > this._u8.byteLength) throw new WireError("truncated i32");
    const v = this._view.getInt32(this._off, true);
    this._off += 4;
    return v;
  }
  u64() {
    if (this._off + 8 > this._u8.byteLength) throw new WireError("truncated u64");
    const v = this._view.getBigUint64(this._off, true);
    this._off += 8;
    return v;
  }
  i64() {
    if (this._off + 8 > this._u8.byteLength) throw new WireError("truncated i64");
    const v = this._view.getBigInt64(this._off, true);
    this._off += 8;
    return v;
  }
  f32() {
    if (this._off + 4 > this._u8.byteLength) throw new WireError("truncated f32");
    const v = this._view.getFloat32(this._off, true);
    this._off += 4;
    return v;
  }
  f64() {
    if (this._off + 8 > this._u8.byteLength) throw new WireError("truncated f64");
    const v = this._view.getFloat64(this._off, true);
    this._off += 8;
    return v;
  }
  count(minElemBytes) {
    const n = this.u32();
    if (n > 0x7fffffff || (minElemBytes > 0 ? n > Math.floor((this._u8.byteLength - this._off) / minElemBytes) : n > 1048576)) {
      throw new WireError("invalid collection length");
    }
    return n;
  }
  boolSlice() {
    const n = this.count(1);
    const out = new Array(n);
    if (n === 0) return out;
    const u8 = this._u8;
    let off = this._off;
    for (let i = 0; i < n; i++) {
      const b = u8[off++];
      if (b > 1) throw new WireError("invalid bool byte");
      out[i] = b === 1;
    }
    this._off = off;
    return out;
  }
  u8Slice() {
    const n = this.count(1);
    const out = new Array(n);
    if (n === 0) return out;
    const u8 = this._u8;
    let off = this._off;
    for (let i = 0; i < n; i++) out[i] = u8[off++];
    this._off = off;
    return out;
  }
  i8Slice() {
    const n = this.count(1);
    const out = new Array(n);
    if (n === 0) return out;
    const u8 = this._u8;
    let off = this._off;
    for (let i = 0; i < n; i++) {
      const b = u8[off++];
      out[i] = b >= 128 ? b - 256 : b;
    }
    this._off = off;
    return out;
  }
  u16Slice() {
    const n = this.count(2);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getUint16(off, true); off += 2; }
    this._off = off;
    return out;
  }
  i16Slice() {
    const n = this.count(2);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getInt16(off, true); off += 2; }
    this._off = off;
    return out;
  }
  u32Slice() {
    const n = this.count(4);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getUint32(off, true); off += 4; }
    this._off = off;
    return out;
  }
  i32Slice() {
    const n = this.count(4);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getInt32(off, true); off += 4; }
    this._off = off;
    return out;
  }
  u64Slice() {
    const n = this.count(8);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getBigUint64(off, true); off += 8; }
    this._off = off;
    return out;
  }
  i64Slice() {
    const n = this.count(8);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getBigInt64(off, true); off += 8; }
    this._off = off;
    return out;
  }
  f32Slice() {
    const n = this.count(4);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getFloat32(off, true); off += 4; }
    this._off = off;
    return out;
  }
  f64Slice() {
    const n = this.count(8);
    const out = new Array(n);
    if (n === 0) return out;
    const view = this._view;
    let off = this._off;
    for (let i = 0; i < n; i++) { out[i] = view.getFloat64(off, true); off += 8; }
    this._off = off;
    return out;
  }
  str() {
    const n = this.count(1);
    try {
      return _TEXT_DEC.decode(this.take(n));
    } catch (_) {
      throw new WireError("invalid UTF-8 string");
    }
  }
  bytes() {
    const n = this.count(1);
    return new Uint8Array(this.take(n));
  }
}
`)
	if g.jsCodecs.Len() > 0 {
		b.WriteString(g.jsCodecs.String())
		b.WriteByte('\n')
	}
	b.WriteString(g.jsApi.String())
	b.WriteString("module.exports = {\n")
	for _, exp := range g.cjsExports {
		fmt.Fprintf(&b, "  %s,\n", exp)
	}
	b.WriteString("};\n")

	envVar := "LOGOS_" + strings.ToUpper(g.p) + "_ADDON"
	out := strings.ReplaceAll(b.String(), "__ENV_VAR__", envVar)
	out = strings.ReplaceAll(out, "__ADDON_FILE__", fmt.Sprintf("%q", g.addonFile))
	return out
}

func (g *nodeGen) renderNapiShimC() string {
	tmpl := `/* Code generated by logos bind. DO NOT EDIT. */
#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

#define NAPI_AUTO_LENGTH ((size_t)-1)

typedef struct napi_env__* napi_env;
typedef struct napi_value__* napi_value;
typedef struct napi_callback_info__* napi_callback_info;
typedef struct napi_deferred__* napi_deferred;
typedef struct napi_async_work__* napi_async_work;

typedef enum {
	napi_ok = 0
} napi_status;

typedef enum {
	napi_undefined,
	napi_null,
	napi_boolean,
	napi_number,
	napi_string,
	napi_symbol,
	napi_object,
	napi_function,
	napi_external,
	napi_bigint
} napi_valuetype;

typedef enum {
	napi_int8_array,
	napi_uint8_array,
	napi_uint8_clamped_array,
	napi_int16_array,
	napi_uint16_array,
	napi_int32_array,
	napi_uint32_array,
	napi_float32_array,
	napi_float64_array,
	napi_bigint64_array,
	napi_biguint64_array
} napi_typedarray_type;

typedef napi_value (*napi_callback)(napi_env env, napi_callback_info info);
typedef void (*napi_async_execute_callback)(napi_env env, void* data);
typedef void (*napi_async_complete_callback)(napi_env env, napi_status status, void* data);
typedef napi_value (*napi_addon_register_func)(napi_env env, napi_value exports);

typedef struct {
	const char* utf8name;
	napi_value name;
	napi_callback method;
	napi_callback getter;
	napi_callback setter;
	napi_value value;
	uint32_t attributes;
	void* data;
} napi_property_descriptor;

typedef struct napi_module {
	int nm_version;
	unsigned int nm_flags;
	const char* nm_filename;
	napi_addon_register_func nm_register_func;
	const char* nm_modname;
	void* nm_priv;
	void* reserved[4];
} napi_module;

extern void napi_module_register(napi_module* mod);
extern napi_status napi_get_cb_info(napi_env env, napi_callback_info cbinfo, size_t* argc, napi_value* argv, napi_value* this_arg, void** data);
extern napi_status napi_typeof(napi_env env, napi_value value, napi_valuetype* result);
extern napi_status napi_get_undefined(napi_env env, napi_value* result);
extern napi_status napi_get_null(napi_env env, napi_value* result);
extern napi_status napi_get_boolean(napi_env env, bool value, napi_value* result);
extern napi_status napi_get_value_bool(napi_env env, napi_value value, bool* result);
extern napi_status napi_get_value_int32(napi_env env, napi_value value, int32_t* result);
extern napi_status napi_get_value_uint32(napi_env env, napi_value value, uint32_t* result);
extern napi_status napi_get_value_int64(napi_env env, napi_value value, int64_t* result);
extern napi_status napi_get_value_double(napi_env env, napi_value value, double* result);
extern napi_status napi_get_value_bigint_int64(napi_env env, napi_value value, int64_t* value_out, bool* lossless);
extern napi_status napi_get_value_bigint_uint64(napi_env env, napi_value value, uint64_t* value_out, bool* lossless);
extern napi_status napi_create_int32(napi_env env, int32_t value, napi_value* result);
extern napi_status napi_create_uint32(napi_env env, uint32_t value, napi_value* result);
extern napi_status napi_create_double(napi_env env, double value, napi_value* result);
extern napi_status napi_create_bigint_int64(napi_env env, int64_t value, napi_value* result);
extern napi_status napi_create_bigint_uint64(napi_env env, uint64_t value, napi_value* result);
extern napi_status napi_create_string_utf8(napi_env env, const char* str, size_t length, napi_value* result);
extern napi_status napi_create_buffer_copy(napi_env env, size_t length, const void* data, void** result_data, napi_value* result);
extern napi_status napi_is_buffer(napi_env env, napi_value value, bool* result);
extern napi_status napi_get_buffer_info(napi_env env, napi_value value, void** data, size_t* length);
extern napi_status napi_is_typedarray(napi_env env, napi_value value, bool* result);
extern napi_status napi_get_typedarray_info(napi_env env, napi_value typedarray, napi_typedarray_type* type, size_t* length, void** data, napi_value* arraybuffer, size_t* byte_offset);
extern napi_status napi_create_error(napi_env env, napi_value code, napi_value msg, napi_value* result);
extern napi_status napi_throw(napi_env env, napi_value error);
extern napi_status napi_set_named_property(napi_env env, napi_value object, const char* utf8name, napi_value value);
extern napi_status napi_define_properties(napi_env env, napi_value object, size_t property_count, const napi_property_descriptor* properties);
extern napi_status napi_create_promise(napi_env env, napi_deferred* deferred, napi_value* promise);
extern napi_status napi_resolve_deferred(napi_env env, napi_deferred deferred, napi_value resolution);
extern napi_status napi_reject_deferred(napi_env env, napi_deferred deferred, napi_value rejection);
extern napi_status napi_create_async_work(napi_env env, napi_value async_resource, napi_value async_resource_name, napi_async_execute_callback execute, napi_async_complete_callback complete, void* data, napi_async_work* result);
extern napi_status napi_queue_async_work(napi_env env, napi_async_work work);
extern napi_status napi_delete_async_work(napi_env env, napi_async_work work);

extern void __CPREFIX___free(void* ptr);
extern int32_t __CPREFIX___handle_release(uint64_t id, int32_t expected_type, char** err_ptr, size_t* err_len);
extern uint64_t __CPREFIX___token_new(void);
extern void __CPREFIX___token_cancel(uint64_t token);
extern void __CPREFIX___token_close(uint64_t token);
extern int32_t __CPREFIX___stream_next(uint64_t stream_id, uint8_t* scratch_ptr, size_t scratch_cap, uint8_t** out_ptr, size_t* out_len, uint8_t* has_item);
extern int32_t __CPREFIX___stream_close(uint64_t stream_id);
extern int32_t __CPREFIX___call(int32_t op, uint64_t token, uint8_t* in_ptr, size_t in_len, uint8_t* scratch_ptr, size_t scratch_cap, uint8_t** out_ptr, size_t* out_len);
__EXT_PROTOS__

static napi_value logos_make_error(napi_env env, int32_t st, const char* msg, size_t len) {
	napi_value code_val = NULL, msg_val = NULL, err_val = NULL, st_val = NULL;
	const char* tag = "ERR_LOGOS_WIRE";
	if (st == 1) tag = "ERR_LOGOS_GO";
	else if (st == 2) tag = "ERR_LOGOS_PANIC";
	else if (st == 3) tag = "ERR_LOGOS_HANDLE";
	napi_create_string_utf8(env, tag, NAPI_AUTO_LENGTH, &code_val);
	if (msg != NULL && len > 0) {
		napi_create_string_utf8(env, msg, len, &msg_val);
	} else {
		napi_create_string_utf8(env, "logos ffi error", NAPI_AUTO_LENGTH, &msg_val);
	}
	napi_create_error(env, code_val, msg_val, &err_val);
	napi_create_int32(env, st, &st_val);
	napi_set_named_property(env, err_val, "logosCode", st_val);
	return err_val;
}

static void logos_throw_status(napi_env env, int32_t st, const char* msg, size_t len) {
	napi_throw(env, logos_make_error(env, st, msg, len));
}

static void logos_throw_owned(napi_env env, int32_t st, char* msg, size_t len) {
	napi_value err_val = logos_make_error(env, st, msg, len);
	if (msg != NULL) __CPREFIX___free(msg);
	napi_throw(env, err_val);
}

static bool logos_get_i64(napi_env env, napi_value v, int64_t* out) {
	napi_valuetype t;
	if (napi_typeof(env, v, &t) != napi_ok) return false;
	if (t == napi_bigint) {
		bool lossless = false;
		return napi_get_value_bigint_int64(env, v, out, &lossless) == napi_ok;
	}
	if (t == napi_number) {
		return napi_get_value_int64(env, v, out) == napi_ok;
	}
	return false;
}

static bool logos_get_u64(napi_env env, napi_value v, uint64_t* out) {
	napi_valuetype t;
	if (napi_typeof(env, v, &t) != napi_ok) return false;
	if (t == napi_bigint) {
		bool lossless = false;
		return napi_get_value_bigint_uint64(env, v, out, &lossless) == napi_ok;
	}
	if (t == napi_number) {
		int64_t tmp = 0;
		if (napi_get_value_int64(env, v, &tmp) != napi_ok || tmp < 0) return false;
		*out = (uint64_t)tmp;
		return true;
	}
	return false;
}

static bool logos_get_bytes(napi_env env, napi_value v, uint8_t** data, size_t* len) {
	bool is_buf = false;
	if (napi_is_buffer(env, v, &is_buf) == napi_ok && is_buf) {
		void* raw = NULL;
		if (napi_get_buffer_info(env, v, &raw, len) != napi_ok) return false;
		*data = (uint8_t*)raw;
		return true;
	}
	bool is_ta = false;
	if (napi_is_typedarray(env, v, &is_ta) == napi_ok && is_ta) {
		napi_typedarray_type ta_type;
		void* raw = NULL;
		napi_value ab = NULL;
		size_t off = 0;
		if (napi_get_typedarray_info(env, v, &ta_type, len, &raw, &ab, &off) != napi_ok) return false;
		if (ta_type != napi_uint8_array && ta_type != napi_uint8_clamped_array) return false;
		*data = (uint8_t*)raw;
		return true;
	}
	return false;
}

static napi_value logos_napi_handle_release(napi_env env, napi_callback_info info) {
	size_t argc = 2;
	napi_value argv[2];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	uint64_t id = 0;
	int32_t type_id = 0;
	if (argc < 2 || !logos_get_u64(env, argv[0], &id) || napi_get_value_int32(env, argv[1], &type_id) != napi_ok) {
		logos_throw_status(env, 4, "invalid handleRelease arguments", 31);
		return NULL;
	}
	char* emsg = NULL;
	size_t elen = 0;
	int32_t st = __CPREFIX___handle_release(id, type_id, &emsg, &elen);
	if (st != 0) {
		logos_throw_owned(env, st, emsg, elen);
		return NULL;
	}
	napi_value undef = NULL;
	napi_get_undefined(env, &undef);
	return undef;
}

static napi_value logos_napi_token_new(napi_env env, napi_callback_info info) {
	(void)info;
	uint64_t id = __CPREFIX___token_new();
	napi_value out = NULL;
	napi_create_bigint_uint64(env, id, &out);
	return out;
}

static napi_value logos_napi_token_cancel(napi_env env, napi_callback_info info) {
	size_t argc = 1;
	napi_value argv[1];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	uint64_t id = 0;
	if (argc >= 1 && logos_get_u64(env, argv[0], &id) && id != 0) {
		__CPREFIX___token_cancel(id);
	}
	napi_value undef = NULL;
	napi_get_undefined(env, &undef);
	return undef;
}

static napi_value logos_napi_token_close(napi_env env, napi_callback_info info) {
	size_t argc = 1;
	napi_value argv[1];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	uint64_t id = 0;
	if (argc >= 1 && logos_get_u64(env, argv[0], &id) && id != 0) {
		__CPREFIX___token_close(id);
	}
	napi_value undef = NULL;
	napi_get_undefined(env, &undef);
	return undef;
}

static napi_value logos_napi_stream_close(napi_env env, napi_callback_info info) {
	size_t argc = 1;
	napi_value argv[1];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	uint64_t id = 0;
	if (argc >= 1 && logos_get_u64(env, argv[0], &id) && id != 0) {
		(void)__CPREFIX___stream_close(id);
	}
	napi_value undef = NULL;
	napi_get_undefined(env, &undef);
	return undef;
}

static napi_value logos_napi_call_sync(napi_env env, napi_callback_info info) {
	size_t argc = 3;
	napi_value argv[3];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	int32_t op = 0;
	uint64_t tok = 0;
	uint8_t* in_ptr = NULL;
	size_t in_len = 0;
	if (argc < 3 ||
		napi_get_value_int32(env, argv[0], &op) != napi_ok ||
		!logos_get_u64(env, argv[1], &tok) ||
		!logos_get_bytes(env, argv[2], &in_ptr, &in_len)) {
		logos_throw_status(env, 4, "invalid callSync arguments", 26);
		return NULL;
	}
	uint8_t scratch[1024];
	uint8_t* out_ptr = NULL;
	size_t out_len = 0;
	int32_t st = __CPREFIX___call(op, tok, in_ptr, in_len, scratch, sizeof(scratch), &out_ptr, &out_len);
	if (st != 0) {
		napi_value err_val = logos_make_error(env, st, (const char*)out_ptr, out_len);
		if (out_ptr != NULL && out_ptr != scratch) __CPREFIX___free(out_ptr);
		napi_throw(env, err_val);
		return NULL;
	}
	napi_value out_buf = NULL;
	napi_create_buffer_copy(env, out_len, out_ptr, NULL, &out_buf);
	if (out_ptr != NULL && out_ptr != scratch) __CPREFIX___free(out_ptr);
	return out_buf;
}

static napi_value logos_napi_stream_next_sync(napi_env env, napi_callback_info info) {
	size_t argc = 1;
	napi_value argv[1];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	uint64_t sid = 0;
	if (argc < 1 || !logos_get_u64(env, argv[0], &sid)) {
		logos_throw_status(env, 3, "invalid stream handle", 21);
		return NULL;
	}
	uint8_t scratch[1024];
	uint8_t* out_ptr = NULL;
	size_t out_len = 0;
	uint8_t present = 0;
	int32_t st = __CPREFIX___stream_next(sid, scratch, sizeof(scratch), &out_ptr, &out_len, &present);
	if (st != 0) {
		napi_value err_val = logos_make_error(env, st, (const char*)out_ptr, out_len);
		if (out_ptr != NULL && out_ptr != scratch) __CPREFIX___free(out_ptr);
		napi_throw(env, err_val);
		return NULL;
	}
	if (present == 0u) {
		if (out_ptr != NULL && out_ptr != scratch) __CPREFIX___free(out_ptr);
		napi_value null_val = NULL;
		napi_get_null(env, &null_val);
		return null_val;
	}
	napi_value out_buf = NULL;
	napi_create_buffer_copy(env, out_len, out_ptr, NULL, &out_buf);
	if (out_ptr != NULL && out_ptr != scratch) __CPREFIX___free(out_ptr);
	return out_buf;
}

typedef struct {
	napi_deferred deferred;
	napi_async_work work;
	bool is_stream;
	int32_t op;
	uint64_t id_or_tok;
	uint8_t* in_copy;
	size_t in_len;
	uint8_t in_inline[256];
	uint8_t out_scratch[1024];
	uint8_t* out_ptr;
	size_t out_len;
	uint8_t present;
	int32_t status;
} logos_async_job_t;

static void logos_async_exec(napi_env env, void* data) {
	(void)env;
	logos_async_job_t* job = (logos_async_job_t*)data;
	if (job->is_stream) {
		job->status = __CPREFIX___stream_next(
			job->id_or_tok,
			job->out_scratch,
			sizeof(job->out_scratch),
			&job->out_ptr,
			&job->out_len,
			&job->present
		);
	} else {
		job->status = __CPREFIX___call(
			job->op,
			job->id_or_tok,
			job->in_copy,
			job->in_len,
			job->out_scratch,
			sizeof(job->out_scratch),
			&job->out_ptr,
			&job->out_len
		);
	}
}

static void logos_async_done(napi_env env, napi_status status, void* data) {
	logos_async_job_t* job = (logos_async_job_t*)data;
	if (status != napi_ok) {
		napi_reject_deferred(env, job->deferred, logos_make_error(env, 4, "napi async work canceled", 24));
	} else if (job->status != 0) {
		napi_value err_val = logos_make_error(env, job->status, (const char*)job->out_ptr, job->out_len);
		napi_reject_deferred(env, job->deferred, err_val);
	} else if (job->is_stream && job->present == 0u) {
		napi_value null_val = NULL;
		napi_get_null(env, &null_val);
		napi_resolve_deferred(env, job->deferred, null_val);
	} else {
		napi_value out_buf = NULL;
		napi_create_buffer_copy(env, job->out_len, job->out_ptr, NULL, &out_buf);
		napi_resolve_deferred(env, job->deferred, out_buf);
	}
	if (job->out_ptr != NULL && job->out_ptr != job->out_scratch) {
		__CPREFIX___free(job->out_ptr);
	}
	if (job->in_copy != NULL && job->in_copy != job->in_inline) {
		free(job->in_copy);
	}
	napi_delete_async_work(env, job->work);
	free(job);
}

static napi_value logos_napi_call_async(napi_env env, napi_callback_info info) {
	size_t argc = 3;
	napi_value argv[3];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	int32_t op = 0;
	uint64_t tok = 0;
	uint8_t* in_ptr = NULL;
	size_t in_len = 0;
	if (argc < 3 ||
		napi_get_value_int32(env, argv[0], &op) != napi_ok ||
		!logos_get_u64(env, argv[1], &tok) ||
		!logos_get_bytes(env, argv[2], &in_ptr, &in_len)) {
		logos_throw_status(env, 4, "invalid callAsync arguments", 27);
		return NULL;
	}
	logos_async_job_t* job = (logos_async_job_t*)calloc(1, sizeof(logos_async_job_t));
	if (job == NULL) {
		logos_throw_status(env, 4, "out of memory", 13);
		return NULL;
	}
	job->is_stream = false;
	job->op = op;
	job->id_or_tok = tok;
	job->in_len = in_len;
	if (in_len > 0) {
		if (in_len <= sizeof(job->in_inline)) {
			job->in_copy = job->in_inline;
		} else {
			job->in_copy = (uint8_t*)malloc(in_len);
			if (job->in_copy == NULL) {
				free(job);
				logos_throw_status(env, 4, "out of memory", 13);
				return NULL;
			}
		}
		memcpy(job->in_copy, in_ptr, in_len);
	}
	napi_value promise = NULL, res_name = NULL;
	napi_create_promise(env, &job->deferred, &promise);
	napi_create_string_utf8(env, "logos:callAsync", NAPI_AUTO_LENGTH, &res_name);
	napi_create_async_work(env, NULL, res_name, logos_async_exec, logos_async_done, job, &job->work);
	napi_queue_async_work(env, job->work);
	return promise;
}

static napi_value logos_napi_stream_next_async(napi_env env, napi_callback_info info) {
	size_t argc = 1;
	napi_value argv[1];
	napi_get_cb_info(env, info, &argc, argv, NULL, NULL);
	uint64_t sid = 0;
	if (argc < 1 || !logos_get_u64(env, argv[0], &sid)) {
		logos_throw_status(env, 3, "invalid stream handle", 21);
		return NULL;
	}
	logos_async_job_t* job = (logos_async_job_t*)calloc(1, sizeof(logos_async_job_t));
	if (job == NULL) {
		logos_throw_status(env, 4, "out of memory", 13);
		return NULL;
	}
	job->is_stream = true;
	job->id_or_tok = sid;
	napi_value promise = NULL, res_name = NULL;
	napi_create_promise(env, &job->deferred, &promise);
	napi_create_string_utf8(env, "logos:streamNextAsync", NAPI_AUTO_LENGTH, &res_name);
	napi_create_async_work(env, NULL, res_name, logos_async_exec, logos_async_done, job, &job->work);
	napi_queue_async_work(env, job->work);
	return promise;
}
__FAST_FNS__

static napi_value logos_napi_init(napi_env env, napi_value exports) {
	const napi_property_descriptor props[] = {
		{"handleRelease", NULL, logos_napi_handle_release, NULL, NULL, NULL, 0, NULL},
		{"tokenNew", NULL, logos_napi_token_new, NULL, NULL, NULL, 0, NULL},
		{"tokenCancel", NULL, logos_napi_token_cancel, NULL, NULL, NULL, 0, NULL},
		{"tokenClose", NULL, logos_napi_token_close, NULL, NULL, NULL, 0, NULL},
		{"streamNextSync", NULL, logos_napi_stream_next_sync, NULL, NULL, NULL, 0, NULL},
		{"streamNextAsync", NULL, logos_napi_stream_next_async, NULL, NULL, NULL, 0, NULL},
		{"streamClose", NULL, logos_napi_stream_close, NULL, NULL, NULL, 0, NULL},
		{"callSync", NULL, logos_napi_call_sync, NULL, NULL, NULL, 0, NULL},
		{"callAsync", NULL, logos_napi_call_async, NULL, NULL, NULL, 0, NULL},
__FAST_PROPS__	};
	napi_define_properties(env, exports, sizeof(props) / sizeof(props[0]), props);
	return exports;
}

static napi_module logos_napi_mod = {
	1,
	0,
	__FILE__,
	logos_napi_init,
	"__MODNAME__",
	NULL,
	{0}
};

__attribute__((constructor)) static void logos_register_napi_addon(void) {
	napi_module_register(&logos_napi_mod);
}
`
	out := strings.ReplaceAll(tmpl, "__CPREFIX__", g.p)
	out = strings.ReplaceAll(out, "__MODNAME__", g.s.Library)
	out = strings.ReplaceAll(out, "__EXT_PROTOS__", strings.TrimSuffix(g.cExtProtos.String(), "\n"))
	out = strings.ReplaceAll(out, "__FAST_FNS__", g.cFastFns.String())
	out = strings.ReplaceAll(out, "__FAST_PROPS__", g.cPropDescs.String())
	return out
}

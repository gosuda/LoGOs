// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"strings"
)

type rustArtifacts struct {
	CrateName string
	CargoToml []byte
	BuildRs   []byte
	LibRs     []byte
}

type rustGen struct {
	s         *nativeSchema
	p         string
	format    string
	codecIDs  map[string]int
	extFns    strings.Builder
	typeDefs  strings.Builder
	codecDefs strings.Builder
	apiDefs   strings.Builder
	usedTypes map[string]bool
}

var rustKeywords = map[string]bool{
	"abstract": true, "as": true, "async": true, "await": true, "become": true,
	"box": true, "break": true, "const": true, "continue": true, "crate": true,
	"do": true, "dyn": true, "else": true, "enum": true, "extern": true,
	"false": true, "final": true, "fn": true, "for": true, "gen": true,
	"if": true, "impl": true, "in": true, "let": true, "loop": true,
	"macro": true, "match": true, "mod": true, "move": true, "mut": true,
	"override": true, "priv": true, "pub": true, "ref": true, "return": true,
	"self": true, "Self": true, "static": true, "struct": true, "super": true,
	"trait": true, "true": true, "try": true, "type": true, "typeof": true,
	"unsafe": true, "unsized": true, "use": true, "virtual": true, "where": true,
	"while": true, "yield": true, "ffi_rt": true,
}

func rustIdent(raw string) string {
	id := snakeIdent(raw)
	if rustKeywords[id] {
		return id + "_"
	}
	return id
}

func rustTypeIdent(raw string) string {
	id := pascalIdent(raw)
	if rustKeywords[id] {
		return id + "_"
	}
	return id
}

func uniqueRustIdents(names []string, reserved map[string]bool) []string {
	used := map[string]bool{}
	for name := range reserved {
		used[name] = true
	}
	out := make([]string, len(names))
	for i, raw := range names {
		base := rustIdent(raw)
		if reserved != nil && reserved[base] {
			base += "_fn"
		}
		id := base
		for n := 2; used[id]; n++ {
			id = fmt.Sprintf("%s_%d", base, n)
		}
		used[id] = true
		out[i] = id
	}
	return out
}

func generateRustBindings(s *nativeSchema, format string) *rustArtifacts {
	g := &rustGen{
		s:         s,
		p:         s.CPrefix,
		format:    format,
		codecIDs:  map[string]int{},
		usedTypes: map[string]bool{},
	}
	for _, sd := range s.Structs {
		g.usedTypes[rustTypeIdent(sd.Name)] = true
	}
	for _, ud := range s.Unions {
		g.usedTypes[rustTypeIdent(ud.Name)] = true
	}
	for _, hd := range s.Handles {
		g.usedTypes[rustTypeIdent(hd.Name)] = true
	}

	for _, sd := range s.Structs {
		g.emitStruct(sd)
	}
	for _, ud := range s.Unions {
		g.emitUnion(ud)
	}
	for _, hd := range s.Handles {
		g.emitHandle(hd)
	}
	g.emitTopLevelFuncs()

	crateName := strings.ReplaceAll(s.CPrefix, "_", "-")
	libIdent := sanitizeCIdent(s.CPrefix)
	return &rustArtifacts{
		CrateName: crateName,
		CargoToml: []byte(g.renderCargoToml(crateName, libIdent)),
		BuildRs:   []byte(g.renderBuildRs(format)),
		LibRs:     []byte(g.renderLibRs()),
	}
}

func (g *rustGen) rustOwnedType(t *bindType) string {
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
		return "String"
	case kindBytes:
		return "Vec<u8>"
	case kindNonNilPtr:
		return g.rustOwnedType(t.Elem)
	case kindStruct:
		return rustTypeIdent(t.Struct.Name)
	case kindUnion:
		return rustTypeIdent(t.Union.Name)
	case kindHandle:
		hName := rustTypeIdent(t.Handle.Name)
		if t.Nullable {
			return "Option<" + hName + ">"
		}
		return hName
	case kindSlice:
		return "Vec<" + g.rustOwnedType(t.Elem) + ">"
	case kindArray:
		return fmt.Sprintf("[%s; %d]", g.rustOwnedType(t.Elem), t.ArrayLen)
	case kindMap:
		return fmt.Sprintf("std::collections::BTreeMap<%s, %s>", g.rustOwnedType(t.MapKey), g.rustOwnedType(t.Elem))
	case kindOption:
		return "Option<" + g.rustOwnedType(t.Elem) + ">"
	}
	return "u64"
}

func (g *rustGen) rustParamType(t *bindType) string {
	switch t.Kind {
	case kindBool, kindInt8, kindInt16, kindInt32, kindInt64, kindInt,
		kindUint8, kindUint16, kindUint32, kindUint64, kindUint,
		kindFloat32, kindFloat64:
		return g.rustOwnedType(t)
	case kindString:
		return "&str"
	case kindBytes:
		return "&[u8]"
	case kindSlice:
		return "&[" + g.rustOwnedType(t.Elem) + "]"
	case kindHandle:
		hName := rustTypeIdent(t.Handle.Name)
		if t.Nullable {
			return "Option<&" + hName + ">"
		}
		return "&" + hName
	default:
		return "&" + g.rustOwnedType(t)
	}
}

func (g *rustGen) rustReturnType(op *bindFunc) string {
	if op.Stream != nil {
		return fmt.Sprintf("crate::ffi_rt::Result<crate::ffi_rt::Stream<%s>>", g.rustOwnedType(op.Stream.Elem))
	}
	switch len(op.Results) {
	case 0:
		return "crate::ffi_rt::Result<()>"
	case 1:
		return fmt.Sprintf("crate::ffi_rt::Result<%s>", g.rustOwnedType(op.Results[0]))
	default:
		parts := make([]string, len(op.Results))
		for i, rt := range op.Results {
			parts[i] = g.rustOwnedType(rt)
		}
		return fmt.Sprintf("crate::ffi_rt::Result<(%s)>", strings.Join(parts, ", "))
	}
}

func (g *rustGen) fastABIRustType(t *bindType) string {
	switch t.Kind {
	case kindBool, kindUint8:
		return "u8"
	case kindInt8:
		return "i8"
	case kindInt16:
		return "i16"
	case kindUint16:
		return "u16"
	case kindInt32:
		return "i32"
	case kindUint32:
		return "u32"
	case kindInt64, kindInt:
		return "i64"
	case kindUint64, kindUint, kindHandle:
		return "u64"
	case kindFloat32:
		return "f32"
	case kindFloat64:
		return "f64"
	}
	return "u64"
}

func (g *rustGen) emitStruct(sd *structDef) {
	stName := rustTypeIdent(sd.Name)
	rawNames := make([]string, len(sd.Fields))
	for i, f := range sd.Fields {
		rawNames[i] = f.Name
	}
	fNames := uniqueRustIdents(rawNames, nil)
	fmt.Fprintf(&g.typeDefs, "#[derive(Debug, Clone, PartialEq)]\npub struct %s {\n", stName)
	for i, f := range sd.Fields {
		if f.Boxed && f.Type.Kind == kindOption {
			fmt.Fprintf(&g.typeDefs, "    pub %s: Option<Box<%s>>,\n", fNames[i], g.rustOwnedType(f.Type.Elem))
		} else if f.Boxed {
			fmt.Fprintf(&g.typeDefs, "    pub %s: Box<%s>,\n", fNames[i], g.rustOwnedType(f.Type))
		} else {
			fmt.Fprintf(&g.typeDefs, "    pub %s: %s,\n", fNames[i], g.rustOwnedType(f.Type))
		}
	}
	g.typeDefs.WriteString("}\n\n")
}

func (g *rustGen) emitUnion(ud *unionDef) {
	uName := rustTypeIdent(ud.Name)
	fmt.Fprintf(&g.typeDefs, "#[derive(Debug, Clone, PartialEq)]\npub enum %s {\n", uName)
	for _, v := range ud.Variants {
		vName := rustTypeIdent(v.Name)
		if v.Boxed {
			fmt.Fprintf(&g.typeDefs, "    %s(Box<%s>),\n", vName, g.rustOwnedType(v.Type))
		} else {
			fmt.Fprintf(&g.typeDefs, "    %s(%s),\n", vName, g.rustOwnedType(v.Type))
		}
	}
	g.typeDefs.WriteString("}\n\n")
}

func (g *rustGen) ensureRustCodec(t *bindType) int {
	if t.Kind == kindNonNilPtr {
		return g.ensureRustCodec(t.Elem)
	}
	if id, ok := g.codecIDs[t.Key]; ok {
		return id
	}
	id := len(g.codecIDs)
	g.codecIDs[t.Key] = id

	ownedT := g.rustOwnedType(t)
	var encParam string
	switch t.Kind {
	case kindString:
		encParam = "&str"
	case kindBytes:
		encParam = "&[u8]"
	case kindSlice:
		encParam = "&[" + g.rustOwnedType(t.Elem) + "]"
	case kindHandle:
		encParam = "u64"
	case kindBool, kindInt8, kindInt16, kindInt32, kindInt64, kindInt,
		kindUint8, kindUint16, kindUint32, kindUint64, kindUint,
		kindFloat32, kindFloat64:
		encParam = ownedT
	default:
		encParam = "&" + ownedT
	}

	encBody, decBody := g.rustCodecBodies(t)
	fmt.Fprintf(&g.codecDefs, "\nfn enc_%d(w: &mut crate::ffi_rt::WireWriter, v: %s) -> bool {\n%s\n}\n", id, encParam, encBody)
	fmt.Fprintf(&g.codecDefs, "\nfn dec_%d(r: &mut crate::ffi_rt::WireReader<'_>) -> Option<%s> {\n%s\n}\n", id, ownedT, decBody)
	return id
}

func (g *rustGen) rustEncExpr(t *bindType, cid int, expr string, isOwnedValue bool) string {
	switch t.Kind {
	case kindNonNilPtr:
		return g.rustEncExpr(t.Elem, cid, expr, isOwnedValue)
	case kindBool, kindInt8, kindInt16, kindInt32, kindInt64, kindInt,
		kindUint8, kindUint16, kindUint32, kindUint64, kindUint,
		kindFloat32, kindFloat64:
		if isOwnedValue {
			return fmt.Sprintf("codecs::enc_%d(&mut w, %s)", cid, expr)
		}
		return fmt.Sprintf("codecs::enc_%d(&mut w, %s)", cid, expr)
	case kindString, kindBytes, kindSlice:
		if isOwnedValue {
			return fmt.Sprintf("codecs::enc_%d(w, %s.as_ref())", cid, expr)
		}
		return fmt.Sprintf("codecs::enc_%d(&mut w, %s)", cid, expr)
	case kindHandle:
		if isOwnedValue {
			if t.Nullable {
				return fmt.Sprintf("codecs::enc_%d(w, %s.as_ref().map(|h| h.raw_id()).unwrap_or(0))", cid, expr)
			}
			return fmt.Sprintf("codecs::enc_%d(w, %s.raw_id())", cid, expr)
		}
		if t.Nullable {
			return fmt.Sprintf("codecs::enc_%d(&mut w, %s.map(|h| h.raw_id()).unwrap_or(0))", cid, expr)
		}
		return fmt.Sprintf("codecs::enc_%d(&mut w, %s.raw_id())", cid, expr)
	default:
		if isOwnedValue {
			return fmt.Sprintf("codecs::enc_%d(w, &%s)", cid, expr)
		}
		return fmt.Sprintf("codecs::enc_%d(&mut w, %s)", cid, expr)
	}
}

func (g *rustGen) rustInnerEncExpr(t *bindType, cid int, expr string) string {
	switch t.Kind {
	case kindNonNilPtr:
		return g.rustInnerEncExpr(t.Elem, cid, expr)
	case kindBool, kindInt8, kindInt16, kindInt32, kindInt64, kindInt,
		kindUint8, kindUint16, kindUint32, kindUint64, kindUint,
		kindFloat32, kindFloat64:
		return fmt.Sprintf("enc_%d(w, %s)", cid, expr)
	case kindString:
		return fmt.Sprintf("enc_%d(w, %s.as_str())", cid, expr)
	case kindBytes, kindSlice:
		return fmt.Sprintf("enc_%d(w, %s.as_slice())", cid, expr)
	case kindHandle:
		if t.Nullable {
			return fmt.Sprintf("enc_%d(w, %s.as_ref().map(|h| h.raw_id()).unwrap_or(0))", cid, expr)
		}
		return fmt.Sprintf("enc_%d(w, %s.raw_id())", cid, expr)
	default:
		return fmt.Sprintf("enc_%d(w, &%s)", cid, expr)
	}
}

func (g *rustGen) rustCodecBodies(t *bindType) (string, string) {
	ownedT := g.rustOwnedType(t)
	switch t.Kind {
	case kindBool:
		return "    w.u8(if v { 1 } else { 0 })",
			"    match r.u8()? {\n        0 => Some(false),\n        1 => Some(true),\n        _ => None,\n    }"
	case kindInt8:
		return "    w.u8(v as u8)", "    Some(r.u8()? as i8)"
	case kindUint8:
		return "    w.u8(v)", "    r.u8()"
	case kindInt16:
		return "    w.u16(v as u16)", "    Some(r.u16()? as i16)"
	case kindUint16:
		return "    w.u16(v)", "    r.u16()"
	case kindInt32:
		return "    w.u32(v as u32)", "    Some(r.u32()? as i32)"
	case kindUint32:
		return "    w.u32(v)", "    r.u32()"
	case kindInt64, kindInt:
		return "    w.u64(v as u64)", "    Some(r.u64()? as i64)"
	case kindUint64, kindUint:
		return "    w.u64(v)", "    r.u64()"
	case kindFloat32:
		return "    w.u32(v.to_bits())", "    Some(f32::from_bits(r.u32()?))"
	case kindFloat64:
		return "    w.u64(v.to_bits())", "    Some(f64::from_bits(r.u64()?))"
	case kindHandle:
		hName := rustTypeIdent(t.Handle.Name)
		if t.Nullable {
			return "    w.u64(v)",
				fmt.Sprintf("    let id = r.u64()?;\n    if id == 0 {\n        Some(None)\n    } else {\n        Some(Some(crate::%s::from_raw(id)))\n    }", hName)
		}
		return "    v != 0 && w.u64(v)",
			fmt.Sprintf("    let id = r.u64()?;\n    if id == 0 {\n        None\n    } else {\n        Some(crate::%s::from_raw(id))\n    }", hName)
	case kindString:
		return "    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    w.u32(v.len() as u32) && w.bytes(v.as_bytes())",
			"    let n = r.u32()? as usize;\n    let b = r.take(n)?;\n    std::str::from_utf8(b).ok().map(str::to_owned)"
	case kindBytes:
		return "    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    w.u32(v.len() as u32) && w.bytes(v)",
			"    let n = r.u32()? as usize;\n    Some(r.take(n)?.to_vec())"
	case kindSlice:
		if enc, dec, ok := g.emitRustFixedSliceCodec(t.Elem); ok {
			return enc, dec
		}
		eid := g.ensureRustCodec(t.Elem)
		enc := fmt.Sprintf("    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    if !w.u32(v.len() as u32) {\n        return false;\n    }\n    for item in v {\n        if !%s {\n            return false;\n        }\n    }\n    true",
			g.rustInnerEncExpr(t.Elem, eid, "(*item)"))
		countGuard := "n > 1_048_576"
		if mw := minWireSize(t.Elem); mw == 1 {
			countGuard = "n > r.remaining()"
		} else if mw > 1 {
			countGuard = fmt.Sprintf("n > r.remaining() / %d", mw)
		}
		dec := fmt.Sprintf("    let n = r.u32()? as usize;\n    if %s {\n        return None;\n    }\n    let mut out = Vec::with_capacity(n);\n    for _ in 0..n {\n        out.push(dec_%d(r)?);\n    }\n    Some(out)",
			countGuard, eid)
		return enc, dec
	case kindArray:
		if t.Elem.Kind == kindUint8 {
			enc := "    w.bytes(v)"
			dec := fmt.Sprintf("    let b = r.take(%d)?;\n    let mut out = [0u8; %d];\n    out.copy_from_slice(b);\n    Some(out)", t.ArrayLen, t.ArrayLen)
			return enc, dec
		}
		eid := g.ensureRustCodec(t.Elem)
		elemT := g.rustOwnedType(t.Elem)
		enc := fmt.Sprintf("    for item in v {\n        if !%s {\n            return false;\n        }\n    }\n    true",
			g.rustInnerEncExpr(t.Elem, eid, "(*item)"))
		dec := fmt.Sprintf("    let mut tmp: Vec<%s> = Vec::with_capacity(%d);\n    for _ in 0..%d {\n        tmp.push(dec_%d(r)?);\n    }\n    <%s as std::convert::TryFrom<Vec<%s>>>::try_from(tmp).ok()",
			elemT, t.ArrayLen, t.ArrayLen, eid, ownedT, elemT)
		return enc, dec
	case kindMap:
		kid := g.ensureRustCodec(t.MapKey)
		vid := g.ensureRustCodec(t.Elem)
		enc := fmt.Sprintf("    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    if !w.u32(v.len() as u32) {\n        return false;\n    }\n    for (k, val) in v {\n        if !%s || !%s {\n            return false;\n        }\n    }\n    true",
			g.rustInnerEncExpr(t.MapKey, kid, "(*k)"),
			g.rustInnerEncExpr(t.Elem, vid, "(*val)"))
		mapGuard := "n > 1_048_576"
		if mw := minWireSize(t.MapKey) + minWireSize(t.Elem); mw == 1 {
			mapGuard = "n > r.remaining()"
		} else if mw > 1 {
			mapGuard = fmt.Sprintf("n > r.remaining() / %d", mw)
		}
		dec := fmt.Sprintf("    let n = r.u32()? as usize;\n    if %s {\n        return None;\n    }\n    let mut out = std::collections::BTreeMap::new();\n    for _ in 0..n {\n        let k = dec_%d(r)?;\n        let val = dec_%d(r)?;\n        out.insert(k, val);\n    }\n    Some(out)",
			mapGuard, kid, vid)
		return enc, dec
	case kindOption:
		eid := g.ensureRustCodec(t.Elem)
		enc := fmt.Sprintf("    match v {\n        None => w.u8(0),\n        Some(inner) => w.u8(1) && %s,\n    }",
			g.rustInnerEncExpr(t.Elem, eid, "(*inner)"))
		dec := fmt.Sprintf("    match r.u8()? {\n        0 => Some(None),\n        1 => Some(Some(dec_%d(r)?)),\n        _ => None,\n    }", eid)
		return enc, dec
	case kindStruct:
		stName := "crate::" + rustTypeIdent(t.Struct.Name)
		if len(t.Struct.Fields) == 0 {
			return "    let _ = (w, v);\n    true",
				fmt.Sprintf("    let _ = r;\n    Some(%s {})", stName)
		}
		rawNames := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawNames[i] = f.Name
		}
		fNames := uniqueRustIdents(rawNames, nil)
		var enc, dec, initFields strings.Builder
		for i, f := range t.Struct.Fields {
			fn := fNames[i]
			fmt.Fprintf(&initFields, "        %s: f_%d,\n", fn, i)
			if f.Boxed && f.Type.Kind == kindOption {
				iid := g.ensureRustCodec(f.Type.Elem)
				fmt.Fprintf(&enc, "    match &v.%s {\n        None => { if !w.u8(0) { return false; } }\n        Some(bx) => { if !w.u8(1) || !%s { return false; } }\n    }\n",
					fn, g.rustInnerEncExpr(f.Type.Elem, iid, "(**bx)"))
				fmt.Fprintf(&dec, "    let f_%d = match r.u8()? {\n        0 => None,\n        1 => Some(Box::new(dec_%d(r)?)),\n        _ => return None,\n    };\n", i, iid)
			} else if f.Boxed {
				iid := g.ensureRustCodec(f.Type)
				fmt.Fprintf(&enc, "    if !%s {\n        return false;\n    }\n", g.rustInnerEncExpr(f.Type, iid, "(*v."+fn+")"))
				fmt.Fprintf(&dec, "    let f_%d = Box::new(dec_%d(r)?);\n", i, iid)
			} else {
				fid := g.ensureRustCodec(f.Type)
				fmt.Fprintf(&enc, "    if !%s {\n        return false;\n    }\n", g.rustInnerEncExpr(f.Type, fid, "v."+fn))
				fmt.Fprintf(&dec, "    let f_%d = dec_%d(r)?;\n", i, fid)
			}
		}
		enc.WriteString("    true")
		fmt.Fprintf(&dec, "    Some(%s {\n%s    })", stName, initFields.String())
		return enc.String(), dec.String()
	case kindUnion:
		uQual := "crate::" + rustTypeIdent(t.Union.Name)
		var enc, dec strings.Builder
		enc.WriteString("    match v {\n")
		dec.WriteString("    match r.u32()? {\n")
		for i, v := range t.Union.Variants {
			vid := g.ensureRustCodec(v.Type)
			vIdent := rustTypeIdent(v.Name)
			if v.Boxed {
				fmt.Fprintf(&enc, "        %s::%s(bx) => w.u32(%d) && %s,\n",
					uQual, vIdent, i+1, g.rustInnerEncExpr(v.Type, vid, "(**bx)"))
				fmt.Fprintf(&dec, "        %d => Some(%s::%s(Box::new(dec_%d(r)?))),\n",
					i+1, uQual, vIdent, vid)
			} else {
				fmt.Fprintf(&enc, "        %s::%s(val) => w.u32(%d) && %s,\n",
					uQual, vIdent, i+1, g.rustInnerEncExpr(v.Type, vid, "(*val)"))
				fmt.Fprintf(&dec, "        %d => Some(%s::%s(dec_%d(r)?)),\n",
					i+1, uQual, vIdent, vid)
			}
		}
		enc.WriteString("    }")
		dec.WriteString("        _ => None,\n    }")
		return enc.String(), dec.String()
	}
	return "    false", "    None"
}

func (g *rustGen) emitRustFixedSliceCodec(elem *bindType) (enc, dec string, ok bool) {
	switch elem.Kind {
	case kindBool:
		enc = "    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    if !w.u32(v.len() as u32) {\n        return false;\n    }\n    let dst = w.alloc(v.len());\n    for (d, &item) in dst.iter_mut().zip(v.iter()) {\n        *d = if item { 1 } else { 0 };\n    }\n    true"
		dec = "    let n = r.u32()? as usize;\n    let raw = r.take(n)?;\n    let mut out = Vec::with_capacity(n);\n    for &b in raw {\n        match b {\n            0 => out.push(false),\n            1 => out.push(true),\n            _ => return None,\n        }\n    }\n    Some(out)"
		return enc, dec, true
	case kindUint8:
		enc = "    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    w.u32(v.len() as u32) && w.bytes(v)"
		dec = "    let n = r.u32()? as usize;\n    Some(r.take(n)?.to_vec())"
		return enc, dec, true
	case kindInt8:
		enc = "    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    if !w.u32(v.len() as u32) {\n        return false;\n    }\n    let dst = w.alloc(v.len());\n    for (d, &item) in dst.iter_mut().zip(v.iter()) {\n        *d = item as u8;\n    }\n    true"
		dec = "    let n = r.u32()? as usize;\n    let raw = r.take(n)?;\n    Some(raw.iter().map(|&b| b as i8).collect())"
		return enc, dec, true
	}

	var width int
	var toBytes, fromBytes string
	switch elem.Kind {
	case kindInt16:
		width, toBytes, fromBytes = 2, "item.to_le_bytes()", "i16::from_le_bytes(arr)"
	case kindUint16:
		width, toBytes, fromBytes = 2, "item.to_le_bytes()", "u16::from_le_bytes(arr)"
	case kindInt32:
		width, toBytes, fromBytes = 4, "item.to_le_bytes()", "i32::from_le_bytes(arr)"
	case kindUint32:
		width, toBytes, fromBytes = 4, "item.to_le_bytes()", "u32::from_le_bytes(arr)"
	case kindInt64, kindInt:
		width, toBytes, fromBytes = 8, "item.to_le_bytes()", "i64::from_le_bytes(arr)"
	case kindUint64, kindUint:
		width, toBytes, fromBytes = 8, "item.to_le_bytes()", "u64::from_le_bytes(arr)"
	case kindFloat32:
		width, toBytes, fromBytes = 4, "item.to_bits().to_le_bytes()", "f32::from_bits(u32::from_le_bytes(arr))"
	case kindFloat64:
		width, toBytes, fromBytes = 8, "item.to_bits().to_le_bytes()", "f64::from_bits(u64::from_le_bytes(arr))"
	default:
		return "", "", false
	}
	enc = fmt.Sprintf("    if v.len() > 0x7fff_ffff {\n        return false;\n    }\n    if !w.u32(v.len() as u32) {\n        return false;\n    }\n    let byte_len = match v.len().checked_mul(%d) {\n        Some(n) => n,\n        None => return false,\n    };\n    let dst = w.alloc(byte_len);\n    for (chunk, &item) in dst.chunks_exact_mut(%d).zip(v.iter()) {\n        chunk.copy_from_slice(&%s);\n    }\n    true",
		width, width, toBytes)
	dec = fmt.Sprintf("    let n = r.u32()? as usize;\n    let byte_len = n.checked_mul(%d)?;\n    let raw = r.take(byte_len)?;\n    let mut out = Vec::with_capacity(n);\n    for chunk in raw.chunks_exact(%d) {\n        let arr: [u8; %d] = match chunk.try_into() {\n            Ok(a) => a,\n            Err(_) => return None,\n        };\n        out.push(%s);\n    }\n    Some(out)",
		width, width, width, fromBytes)
	return enc, dec, true
}

func (g *rustGen) emitHandle(hd *handleDef) {
	hName := rustTypeIdent(hd.Name)
	reserved := map[string]bool{
		"from_raw": true,
		"raw_id":   true,
		"is_open":  true,
		"close":    true,
	}
	rawM := make([]string, len(hd.Methods))
	for i, m := range hd.Methods {
		rawM[i] = m.Name
	}
	mNames := uniqueRustIdents(rawM, reserved)

	fmt.Fprintf(&g.apiDefs, `pub struct %s {
    id: std::sync::atomic::AtomicU64,
}

impl %s {
    pub(crate) fn from_raw(id: u64) -> Self {
        Self {
            id: std::sync::atomic::AtomicU64::new(id),
        }
    }

    pub fn raw_id(&self) -> u64 {
        self.id.load(std::sync::atomic::Ordering::Acquire)
    }

    pub fn is_open(&self) -> bool {
        self.raw_id() != 0
    }

    pub fn close(&self) -> crate::ffi_rt::Result<()> {
        let cur = self.id.swap(0, std::sync::atomic::Ordering::AcqRel);
        let mut emsg: *mut u8 = std::ptr::null_mut();
        let mut elen: usize = 0;
        let st = unsafe { ffi_sys::%s_handle_release(cur, %d, &mut emsg, &mut elen) };
        if st == 0 {
            Ok(())
        } else {
            Err(ffi_rt::take_c_error(st, emsg, elen))
        }
    }
`, hName, hName, g.p, hd.TypeID)

	for i, m := range hd.Methods {
		g.emitCallable(&g.apiDefs, m, mNames[i], "    ")
	}

	fmt.Fprintf(&g.apiDefs, `}

impl Drop for %s {
    fn drop(&mut self) {
        let cur = *self.id.get_mut();
        if cur != 0 {
            *self.id.get_mut() = 0;
            let mut emsg: *mut u8 = std::ptr::null_mut();
            let mut elen: usize = 0;
            unsafe {
                let _ = ffi_sys::%s_handle_release(cur, %d, &mut emsg, &mut elen);
                if !emsg.is_null() {
                    ffi_sys::%s_free(emsg.cast());
                }
            }
        }
    }
}

`, hName, g.p, hd.TypeID, g.p)
}

func (g *rustGen) emitTopLevelFuncs() {
	rawF := make([]string, len(g.s.Funcs))
	for i, fn := range g.s.Funcs {
		rawF[i] = fn.Name
	}
	fNames := uniqueRustIdents(rawF, nil)
	for i, fn := range g.s.Funcs {
		g.emitCallable(&g.apiDefs, fn, fNames[i], "")
	}
}

func (g *rustGen) emitCallable(dst *strings.Builder, op *bindFunc, fnName, indent string) {
	rawP := make([]string, len(op.Params))
	for i, p := range op.Params {
		rawP[i] = p.Name
	}
	reserved := map[string]bool{
		"token": true, "w": true, "r": true, "st": true,
		"fast_out": true, "emsg": true, "elen": true,
		"in_bytes": true, "out_stack": true, "out_ptr": true, "out_len": true,
		"out_slice": true, "_guard": true, "res": true, "sid": true,
	}
	for i := range op.Results {
		reserved[fmt.Sprintf("r%d", i)] = true
	}
	pNames := uniqueRustIdents(rawP, reserved)

	var sigParts []string
	if op.Recv != nil {
		sigParts = append(sigParts, "&self")
	}
	if op.WithContext {
		sigParts = append(sigParts, "token: &crate::ffi_rt::CancelToken")
	}
	for i, p := range op.Params {
		sigParts = append(sigParts, fmt.Sprintf("%s: %s", pNames[i], g.rustParamType(p.Type)))
	}
	retT := g.rustReturnType(op)

	fmt.Fprintf(dst, "\n%spub fn %s(%s) -> %s {\n", indent, fnName, strings.Join(sigParts, ", "), retT)
	if op.FastSym != "" {
		g.emitFastRustBody(dst, op, pNames, indent+"    ")
	} else if op.Stream != nil {
		g.emitStreamRustBody(dst, op, pNames, indent+"    ")
	} else {
		g.emitWireRustBody(dst, op, pNames, indent+"    ")
	}
	fmt.Fprintf(dst, "%s}\n", indent)
}

func (g *rustGen) emitFastRustBody(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	var extArgs []string
	var callArgs []string
	if op.Recv != nil {
		extArgs = append(extArgs, "recv: u64")
		callArgs = append(callArgs, "self.raw_id()")
	}
	for i, p := range op.Params {
		ft := g.fastABIRustType(p.Type)
		extArgs = append(extArgs, fmt.Sprintf("a%d: %s", i, ft))
		switch p.Type.Kind {
		case kindBool:
			callArgs = append(callArgs, fmt.Sprintf("if %s { 1u8 } else { 0u8 }", pNames[i]))
		case kindHandle:
			if p.Type.Nullable {
				callArgs = append(callArgs, fmt.Sprintf("%s.map(|h| h.raw_id()).unwrap_or(0)", pNames[i]))
			} else {
				callArgs = append(callArgs, pNames[i]+".raw_id()")
			}
		default:
			callArgs = append(callArgs, fmt.Sprintf("%s as %s", pNames[i], ft))
		}
	}
	if len(op.Results) == 1 {
		ft := g.fastABIRustType(op.Results[0])
		extArgs = append(extArgs, fmt.Sprintf("out: *mut %s", ft))
		callArgs = append(callArgs, "&mut fast_out")
	}
	extArgs = append(extArgs, "err_ptr: *mut *mut u8", "err_len: *mut usize")
	callArgs = append(callArgs, "&mut emsg", "&mut elen")
	fmt.Fprintf(&g.extFns, "    pub(super) fn %s(%s) -> i32;\n", op.FastSym, strings.Join(extArgs, ", "))

	fmt.Fprintf(dst, "%slet mut emsg: *mut u8 = std::ptr::null_mut();\n%slet mut elen: usize = 0;\n", ind, ind)
	if len(op.Results) == 1 {
		ft := g.fastABIRustType(op.Results[0])
		zeroLit := "0"
		if ft == "f32" || ft == "f64" {
			zeroLit = "0.0"
		}
		fmt.Fprintf(dst, "%slet mut fast_out: %s = %s;\n", ind, ft, zeroLit)
	}
	fmt.Fprintf(dst, "%slet st = unsafe { ffi_sys::%s(%s) };\n", ind, op.FastSym, strings.Join(callArgs, ", "))
	fmt.Fprintf(dst, "%sif st != 0 {\n%s    return Err(ffi_rt::take_c_error(st, emsg, elen));\n%s}\n", ind, ind, ind)
	if len(op.Results) == 0 {
		fmt.Fprintf(dst, "%sOk(())\n", ind)
		return
	}
	rt := op.Results[0]
	switch rt.Kind {
	case kindBool:
		fmt.Fprintf(dst, "%sOk(fast_out != 0)\n", ind)
	case kindHandle:
		hName := rustTypeIdent(rt.Handle.Name)
		if rt.Nullable {
			fmt.Fprintf(dst, "%sif fast_out == 0 {\n%s    Ok(None)\n%s} else {\n%s    Ok(Some(%s::from_raw(fast_out)))\n%s}\n",
				ind, ind, ind, ind, hName, ind)
		} else {
			fmt.Fprintf(dst, "%sOk(%s::from_raw(fast_out))\n", ind, hName)
		}
	default:
		fmt.Fprintf(dst, "%sOk(fast_out as %s)\n", ind, g.rustOwnedType(rt))
	}
}

func (g *rustGen) emitWireRustBody(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	fmt.Fprintf(dst, "%slet mut w = ffi_rt::WireWriter::new();\n", ind)
	if op.Recv != nil {
		fmt.Fprintf(dst, "%sif !w.u64(self.raw_id()) {\n%s    return Err(ffi_rt::LogosError::Wire(\"failed to encode receiver\".to_owned()));\n%s}\n", ind, ind, ind)
	}
	for i, p := range op.Params {
		cid := g.ensureRustCodec(p.Type)
		fmt.Fprintf(dst, "%sif !%s {\n%s    return Err(ffi_rt::LogosError::Wire(\"failed to encode argument %d\".to_owned()));\n%s}\n",
			ind, g.rustEncExpr(p.Type, cid, pNames[i], false), ind, i, ind)
	}
	tokExpr := "0u64"
	if op.WithContext {
		tokExpr = "token.raw_id()"
	}
	fmt.Fprintf(dst, "%slet in_bytes = w.as_slice();\n%slet mut out_stack = [0u8; 1024];\n%slet mut out_ptr: *mut u8 = std::ptr::null_mut();\n%slet mut out_len: usize = 0;\n",
		ind, ind, ind, ind)
	fmt.Fprintf(dst, "%slet st = unsafe {\n%s    ffi_sys::%s_call(%d, %s, in_bytes.as_ptr(), in_bytes.len(), out_stack.as_mut_ptr(), out_stack.len(), &mut out_ptr, &mut out_len)\n%s};\n",
		ind, ind, g.p, op.OpID, tokExpr, ind)
	fmt.Fprintf(dst, "%sif st != 0 {\n%s    return Err(ffi_rt::take_wire_error(st, out_ptr, out_len, out_stack.as_mut_ptr()));\n%s}\n",
		ind, ind, ind)
	fmt.Fprintf(dst, "%slet _guard = ffi_rt::OutGuard::new(out_ptr, out_stack.as_mut_ptr());\n", ind)
	if len(op.Results) == 0 {
		fmt.Fprintf(dst, "%sOk(())\n", ind)
		return
	}
	fmt.Fprintf(dst, "%slet out_slice = ffi_rt::slice_from_raw(out_ptr, out_len);\n%slet mut r = ffi_rt::WireReader::new(out_slice);\n", ind, ind)
	if len(op.Results) == 1 {
		rcid := g.ensureRustCodec(op.Results[0])
		fmt.Fprintf(dst, "%slet res = codecs::dec_%d(&mut r).ok_or_else(|| ffi_rt::LogosError::Wire(\"failed to decode result\".to_owned()))?;\n%sif !r.is_end() {\n%s    return Err(ffi_rt::LogosError::Wire(\"trailing bytes in result payload\".to_owned()));\n%s}\n%sOk(res)\n",
			ind, rcid, ind, ind, ind, ind)
		return
	}
	var resVars []string
	for i, rt := range op.Results {
		rcid := g.ensureRustCodec(rt)
		v := fmt.Sprintf("r%d", i)
		resVars = append(resVars, v)
		fmt.Fprintf(dst, "%slet %s = codecs::dec_%d(&mut r).ok_or_else(|| ffi_rt::LogosError::Wire(\"failed to decode result %d\".to_owned()))?;\n",
			ind, v, rcid, i)
	}
	fmt.Fprintf(dst, "%sif !r.is_end() {\n%s    return Err(ffi_rt::LogosError::Wire(\"trailing bytes in result payload\".to_owned()));\n%s}\n%sOk((%s))\n",
		ind, ind, ind, ind, strings.Join(resVars, ", "))
}

func (g *rustGen) emitStreamRustBody(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	ecid := g.ensureRustCodec(op.Stream.Elem)
	fmt.Fprintf(dst, "%slet mut w = ffi_rt::WireWriter::new();\n", ind)
	if op.Recv != nil {
		fmt.Fprintf(dst, "%sif !w.u64(self.raw_id()) {\n%s    return Err(ffi_rt::LogosError::Wire(\"failed to encode receiver\".to_owned()));\n%s}\n", ind, ind, ind)
	}
	for i, p := range op.Params {
		cid := g.ensureRustCodec(p.Type)
		fmt.Fprintf(dst, "%sif !%s {\n%s    return Err(ffi_rt::LogosError::Wire(\"failed to encode argument %d\".to_owned()));\n%s}\n",
			ind, g.rustEncExpr(p.Type, cid, pNames[i], false), ind, i, ind)
	}
	tokExpr := "0u64"
	if op.WithContext {
		tokExpr = "token.raw_id()"
	}
	fmt.Fprintf(dst, "%slet in_bytes = w.as_slice();\n%slet mut out_stack = [0u8; 32];\n%slet mut out_ptr: *mut u8 = std::ptr::null_mut();\n%slet mut out_len: usize = 0;\n",
		ind, ind, ind, ind)
	fmt.Fprintf(dst, "%slet st = unsafe {\n%s    ffi_sys::%s_call(%d, %s, in_bytes.as_ptr(), in_bytes.len(), out_stack.as_mut_ptr(), out_stack.len(), &mut out_ptr, &mut out_len)\n%s};\n",
		ind, ind, g.p, op.OpID, tokExpr, ind)
	fmt.Fprintf(dst, "%sif st != 0 {\n%s    return Err(ffi_rt::take_wire_error(st, out_ptr, out_len, out_stack.as_mut_ptr()));\n%s}\n",
		ind, ind, ind)
	fmt.Fprintf(dst, "%slet _guard = ffi_rt::OutGuard::new(out_ptr, out_stack.as_mut_ptr());\n%slet out_slice = ffi_rt::slice_from_raw(out_ptr, out_len);\n%slet mut r = ffi_rt::WireReader::new(out_slice);\n",
		ind, ind, ind)
	fmt.Fprintf(dst, "%slet sid = r.u64().filter(|_| r.is_end()).ok_or_else(|| ffi_rt::LogosError::Wire(\"failed to decode stream handle\".to_owned()))?;\n%sOk(ffi_rt::Stream::new(sid, codecs::dec_%d))\n",
		ind, ind, ecid)
}

func (g *rustGen) renderCargoToml(crateName, libIdent string) string {
	return fmt.Sprintf(`# Code generated by logos bind. DO NOT EDIT.
[package]
name = %q
version = "0.1.0"
edition = "2021"
build = "build.rs"

[lib]
name = %q
path = "src/lib.rs"
`, crateName, libIdent)
}

func (g *rustGen) renderBuildRs(format string) string {
	return fmt.Sprintf(`// Code generated by logos bind. DO NOT EDIT.
use std::env;
use std::path::PathBuf;

fn main() {
    let manifest = PathBuf::from(env::var("CARGO_MANIFEST_DIR").expect("CARGO_MANIFEST_DIR"));
    let lib_dir = env::var("LOGOS_LIB_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|_| manifest.join("lib"));
    println!("cargo:rerun-if-changed={}", lib_dir.display());
    println!("cargo:rerun-if-env-changed=LOGOS_LIB_DIR");
    println!("cargo:rustc-link-search=native={}", lib_dir.display());

    let default_mode = %q;
    let static_archive = lib_dir.join("lib%s.a");
    let use_static = default_mode == "static" || (default_mode == "source" && static_archive.exists());

    if use_static {
        println!("cargo:rustc-link-lib=static=%s");
        let target_os = env::var("CARGO_CFG_TARGET_OS").unwrap_or_default();
        if target_os == "linux" {
            println!("cargo:rustc-link-lib=dylib=pthread");
            println!("cargo:rustc-link-lib=dylib=dl");
            println!("cargo:rustc-link-lib=dylib=m");
        } else if target_os == "macos" {
            println!("cargo:rustc-link-lib=framework=CoreFoundation");
            println!("cargo:rustc-link-lib=framework=Security");
            println!("cargo:rustc-link-lib=dylib=resolv");
        }
    } else {
        println!("cargo:rustc-link-lib=dylib=%s");
        let target_os = env::var("CARGO_CFG_TARGET_OS").unwrap_or_default();
        if target_os == "linux" || target_os == "macos" {
            println!("cargo:rustc-link-arg=-Wl,-rpath,{}", lib_dir.display());
        }
    }
}
`, format, g.s.rustLibrary(), g.s.rustLibrary(), g.s.rustLibrary())
}

func (g *rustGen) renderLibRs() string {
	var b strings.Builder
	b.WriteString("// Code generated by logos bind. DO NOT EDIT.\n")
	if g.format != "static" {
		b.WriteString(`//! # Native library deployment
//!
//! This crate uses a shared Go native library. Cargo does not propagate this
//! dependency crate's runtime library path into a consuming executable. Before
//! running that executable, install the library in the system loader path,
//! copy it beside the executable, or set LD_LIBRARY_PATH on Linux,
//! DYLD_LIBRARY_PATH on macOS, or PATH on Windows to the directory holding
//! the packaged native library. LOGOS_LIB_DIR only selects the library
//! directory while compiling this crate; it does not configure the runtime
//! loader for downstream applications.

`)
	}
	b.WriteString(`//! # String compatibility
//!
//! Go strings are exposed as UTF-8 Rust String values. Go strings are byte
//! sequences and need not be UTF-8; if the Go library returns non-UTF-8 string
//! bytes, this crate reports a wire error instead of lossy conversion.

`)
	b.WriteString("#![deny(unsafe_op_in_unsafe_fn)]\n\n")
	b.WriteString("#[allow(dead_code)]\nmod ffi_sys {\n    extern \"C\" {\n")
	fmt.Fprintf(&b, "        pub(super) fn %s_free(ptr: *mut std::ffi::c_void);\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_handle_release(id: u64, expected_type: i32, err_ptr: *mut *mut u8, err_len: *mut usize) -> i32;\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_token_new() -> u64;\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_token_cancel(token: u64);\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_token_close(token: u64);\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_stream_next(stream_id: u64, scratch_ptr: *mut u8, scratch_cap: usize, out_ptr: *mut *mut u8, out_len: *mut usize, has_item: *mut u8) -> i32;\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_stream_close(stream_id: u64) -> i32;\n", g.p)
	fmt.Fprintf(&b, "        pub(super) fn %s_call(op: i32, token: u64, in_ptr: *const u8, in_len: usize, scratch_ptr: *mut u8, scratch_cap: usize, out_ptr: *mut *mut u8, out_len: *mut usize) -> i32;\n", g.p)
	if g.extFns.Len() > 0 {
		b.WriteString(g.extFns.String())
	}
	b.WriteString("    }\n}\n\n")

	rtCode := `#[allow(dead_code)]
pub mod ffi_rt {
    use std::fmt;
    use std::sync::atomic::{AtomicU64, Ordering};

    #[derive(Debug, Clone, PartialEq, Eq)]
    pub enum LogosError {
        Go(String),
        Panic(String),
        InvalidHandle(String),
        Wire(String),
    }

    impl fmt::Display for LogosError {
        fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
            match self {
                LogosError::Go(m) => write!(f, "{}", m),
                LogosError::Panic(m) => write!(f, "{}", m),
                LogosError::InvalidHandle(m) => write!(f, "{}", m),
                LogosError::Wire(m) => write!(f, "{}", m),
            }
        }
    }

    impl std::error::Error for LogosError {}

    pub type Result<T> = std::result::Result<T, LogosError>;

    pub(crate) fn error_from_code(code: i32, msg: String) -> LogosError {
        match code {
            1 => LogosError::Go(msg),
            2 => LogosError::Panic(msg),
            3 => LogosError::InvalidHandle(msg),
            _ => LogosError::Wire(msg),
        }
    }

    pub(crate) fn slice_from_raw<'a>(ptr: *const u8, len: usize) -> &'a [u8] {
        if ptr.is_null() || len == 0 {
            &[]
        } else {
            unsafe { std::slice::from_raw_parts(ptr, len) }
        }
    }

    pub(crate) fn take_c_error(code: i32, ptr: *mut u8, len: usize) -> LogosError {
        let msg = if ptr.is_null() || len == 0 {
            String::new()
        } else {
            String::from_utf8_lossy(slice_from_raw(ptr, len)).into_owned()
        };
        if !ptr.is_null() {
            unsafe { super::ffi_sys::__CPREFIX___free(ptr.cast()) };
        }
        error_from_code(code, msg)
    }

    pub(crate) fn take_wire_error(code: i32, ptr: *mut u8, len: usize, stack_ptr: *mut u8) -> LogosError {
        let msg = if ptr.is_null() || len == 0 {
            String::new()
        } else {
            String::from_utf8_lossy(slice_from_raw(ptr, len)).into_owned()
        };
        if !ptr.is_null() && ptr != stack_ptr {
            unsafe { super::ffi_sys::__CPREFIX___free(ptr.cast()) };
        }
        error_from_code(code, msg)
    }

    pub(crate) struct OutGuard {
        ptr: *mut u8,
        stack_ptr: *mut u8,
    }

    impl OutGuard {
        pub(crate) fn new(ptr: *mut u8, stack_ptr: *mut u8) -> Self {
            Self { ptr, stack_ptr }
        }
    }

    impl Drop for OutGuard {
        fn drop(&mut self) {
            if !self.ptr.is_null() && self.ptr != self.stack_ptr {
                unsafe { super::ffi_sys::__CPREFIX___free(self.ptr.cast()) };
            }
        }
    }

    pub(crate) struct WireWriter {
        stack: [u8; 1024],
        len: usize,
        heap: Option<Vec<u8>>,
    }

    impl WireWriter {
        pub(crate) fn new() -> Self {
            Self {
                stack: [0u8; 1024],
                len: 0,
                heap: None,
            }
        }

        pub(crate) fn as_slice(&self) -> &[u8] {
            match &self.heap {
                Some(v) => v.as_slice(),
                None => &self.stack[..self.len],
            }
        }

        pub(crate) fn alloc(&mut self, n: usize) -> &mut [u8] {
            if self.heap.is_none() && n <= self.stack.len() - self.len {
                let start = self.len;
                self.len += n;
                return &mut self.stack[start..start + n];
            }
            if self.heap.is_none() {
                let mut v = Vec::with_capacity((self.len + n).max(2048));
                v.extend_from_slice(&self.stack[..self.len]);
                self.heap = Some(v);
            }
            let v = self.heap.as_mut().unwrap();
            let start = v.len();
            v.resize(start + n, 0);
            &mut v[start..start + n]
        }

        pub(crate) fn bytes(&mut self, src: &[u8]) -> bool {
            if src.is_empty() {
                return true;
            }
            if let Some(v) = &mut self.heap {
                v.extend_from_slice(src);
                return true;
            }
            if src.len() <= self.stack.len() - self.len {
                self.stack[self.len..self.len + src.len()].copy_from_slice(src);
                self.len += src.len();
                return true;
            }
            let mut v = Vec::with_capacity((self.len + src.len()).max(2048));
            v.extend_from_slice(&self.stack[..self.len]);
            v.extend_from_slice(src);
            self.heap = Some(v);
            true
        }

        pub(crate) fn u8(&mut self, v: u8) -> bool {
            self.bytes(&[v])
        }

        pub(crate) fn u16(&mut self, v: u16) -> bool {
            self.bytes(&v.to_le_bytes())
        }

        pub(crate) fn u32(&mut self, v: u32) -> bool {
            self.bytes(&v.to_le_bytes())
        }

        pub(crate) fn u64(&mut self, v: u64) -> bool {
            self.bytes(&v.to_le_bytes())
        }
    }

    pub(crate) struct WireReader<'a> {
        data: &'a [u8],
        off: usize,
    }

    impl<'a> WireReader<'a> {
        pub(crate) fn new(data: &'a [u8]) -> Self {
            Self { data, off: 0 }
        }

        pub(crate) fn remaining(&self) -> usize {
            self.data.len() - self.off
        }

        pub(crate) fn is_end(&self) -> bool {
            self.off == self.data.len()
        }

        pub(crate) fn take(&mut self, n: usize) -> Option<&'a [u8]> {
            if self.remaining() < n {
                return None;
            }
            let s = &self.data[self.off..self.off + n];
            self.off += n;
            Some(s)
        }

        pub(crate) fn u8(&mut self) -> Option<u8> {
            Some(self.take(1)?[0])
        }

        pub(crate) fn u16(&mut self) -> Option<u16> {
            let b = self.take(2)?;
            Some(u16::from_le_bytes([b[0], b[1]]))
        }

        pub(crate) fn u32(&mut self) -> Option<u32> {
            let b = self.take(4)?;
            Some(u32::from_le_bytes([b[0], b[1], b[2], b[3]]))
        }

        pub(crate) fn u64(&mut self) -> Option<u64> {
            let b = self.take(8)?;
            Some(u64::from_le_bytes([b[0], b[1], b[2], b[3], b[4], b[5], b[6], b[7]]))
        }
    }

    pub struct CancelToken {
        id: AtomicU64,
    }

    impl CancelToken {
        pub fn new() -> Self {
            let id = unsafe { super::ffi_sys::__CPREFIX___token_new() };
            Self {
                id: AtomicU64::new(id),
            }
        }

        pub fn none() -> Self {
            Self {
                id: AtomicU64::new(0),
            }
        }

        pub fn raw_id(&self) -> u64 {
            self.id.load(Ordering::Acquire)
        }

        pub fn cancel(&self) {
            let id = self.raw_id();
            if id != 0 {
                unsafe { super::ffi_sys::__CPREFIX___token_cancel(id) };
            }
        }

        pub fn close(&self) {
            let id = self.id.swap(0, Ordering::AcqRel);
            if id != 0 {
                unsafe { super::ffi_sys::__CPREFIX___token_close(id) };
            }
        }
    }

    impl Default for CancelToken {
        fn default() -> Self {
            Self::new()
        }
    }

    impl Drop for CancelToken {
        fn drop(&mut self) {
            let id = *self.id.get_mut();
            if id != 0 {
                *self.id.get_mut() = 0;
                unsafe { super::ffi_sys::__CPREFIX___token_close(id) };
            }
        }
    }

    pub struct Stream<T> {
        id: u64,
        dec: fn(&mut WireReader<'_>) -> Option<T>,
    }

    impl<T> Stream<T> {
        pub(crate) fn new(id: u64, dec: fn(&mut WireReader<'_>) -> Option<T>) -> Self {
            Self { id, dec }
        }

        pub fn close(&mut self) {
            if self.id != 0 {
                let id = self.id;
                self.id = 0;
                unsafe {
                    let _ = super::ffi_sys::__CPREFIX___stream_close(id);
                }
            }
        }
    }

    impl<T> Iterator for Stream<T> {
        type Item = Result<T>;

        fn next(&mut self) -> Option<Self::Item> {
            if self.id == 0 {
                return None;
            }
            let mut scratch = [0u8; 1024];
            let mut out_ptr: *mut u8 = std::ptr::null_mut();
            let mut out_len: usize = 0;
            let mut present: u8 = 0;
            let st = unsafe {
                super::ffi_sys::__CPREFIX___stream_next(
                    self.id,
                    scratch.as_mut_ptr(),
                    scratch.len(),
                    &mut out_ptr,
                    &mut out_len,
                    &mut present,
                )
            };
            if st != 0 {
                self.id = 0;
                return Some(Err(take_wire_error(st, out_ptr, out_len, scratch.as_mut_ptr())));
            }
            if present == 0 {
                self.id = 0;
                if !out_ptr.is_null() && out_ptr != scratch.as_mut_ptr() {
                    unsafe { super::ffi_sys::__CPREFIX___free(out_ptr.cast()) };
                }
                return None;
            }
            let _guard = OutGuard::new(out_ptr, scratch.as_mut_ptr());
            let slice = slice_from_raw(out_ptr, out_len);
            let mut r = WireReader::new(slice);
            match (self.dec)(&mut r).filter(|_| r.is_end()) {
                Some(item) => Some(Ok(item)),
                None => {
                    self.close();
                    Some(Err(LogosError::Wire("failed to decode stream item".to_owned())))
                }
            }
        }
    }

    impl<T> Drop for Stream<T> {
        fn drop(&mut self) {
            self.close();
        }
    }
}

`
	b.WriteString(strings.ReplaceAll(rtCode, "__CPREFIX__", g.p))

	for _, name := range []string{"LogosError", "Result", "CancelToken", "Stream"} {
		if !g.usedTypes[name] {
			fmt.Fprintf(&b, "pub use ffi_rt::%s;\n", name)
		}
	}
	b.WriteByte('\n')

	if g.typeDefs.Len() > 0 {
		b.WriteString(g.typeDefs.String())
	}

	if g.codecDefs.Len() > 0 {
		b.WriteString("#[allow(dead_code, unused_parens)]\nmod codecs {\n    use super::*;\n")
		for _, line := range strings.Split(strings.TrimSuffix(g.codecDefs.String(), "\n"), "\n") {
			if strings.HasPrefix(line, "fn ") {
				b.WriteString("    pub(super) " + line + "\n")
			} else if line == "" {
				b.WriteByte('\n')
			} else {
				b.WriteString("    " + line + "\n")
			}
		}
		b.WriteString("}\n\n")
	}

	b.WriteString(g.apiDefs.String())
	return b.String()
}

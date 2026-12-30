// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/types"
	"strings"
)

type pythonArtifacts struct {
	PkgDir        string
	PyProjectToml []byte
	SetupPy       []byte
	InitPy        []byte
	FfiPy         []byte
	PyTyped       []byte
}

type pyGen struct {
	s            *nativeSchema
	p            string
	pkgDir       string
	platformTag  string
	codecIDs     map[string]int
	typeNames    map[pyTypeKey]string
	variantNames map[*unionVariant]string
	moduleNames  *pyNameAllocator
	fastSetup    strings.Builder
	codecDefs    strings.Builder
	typeDefs     strings.Builder
	apiDefs      strings.Builder
	exports      []string
	usedTypes    map[string]bool
}

var pyKeywords = map[string]bool{
	"False": true, "None": true, "True": true, "and": true, "as": true,
	"assert": true, "async": true, "await": true, "break": true, "class": true,
	"continue": true, "def": true, "del": true, "elif": true, "else": true,
	"except": true, "finally": true, "for": true, "from": true, "global": true,
	"if": true, "import": true, "in": true, "is": true, "lambda": true,
	"match": true, "nonlocal": true, "not": true, "or": true, "pass": true,
	"raise": true, "return": true, "try": true, "type": true, "while": true,
	"with": true, "yield": true, "self": true, "cls": true, "_ffi": true,
}

func pyIdent(raw string) string {
	id := snakeIdent(raw)
	if pyKeywords[id] {
		return id + "_"
	}
	return id
}

func pyTypeIdent(raw string) string {
	id := pascalIdent(raw)
	if pyKeywords[id] {
		return id + "_"
	}
	return id
}

func uniquePyIdents(names []string, reserved map[string]bool) []string {
	used := map[string]bool{}
	for name := range reserved {
		used[name] = true
	}
	out := make([]string, len(names))
	for i, raw := range names {
		base := pyIdent(raw)
		id := base
		if reserved != nil && reserved[id] {
			base += "_fn"
			id = base
		}
		for n := 2; used[id]; n++ {
			id = fmt.Sprintf("%s_%d", base, n)
		}
		used[id] = true
		out[i] = id
	}
	return out
}

type pyNameAllocator struct {
	used map[string]bool
}

func newPyNameAllocator(reserved map[string]bool) *pyNameAllocator {
	a := &pyNameAllocator{used: map[string]bool{}}
	for name := range reserved {
		a.used[name] = true
	}
	return a
}

func (a *pyNameAllocator) alloc(base string) string {
	id := base
	for n := 2; a.used[id]; n++ {
		id = fmt.Sprintf("%s_%d", base, n)
	}
	a.used[id] = true
	return id
}

type pyCallableNames struct {
	sync  string
	async string
}

func allocPyCallableNames(a *pyNameAllocator, op *bindFunc) pyCallableNames {
	names := pyCallableNames{sync: a.alloc(pyIdent(op.Name))}
	if op.Stream == nil {
		names.async = a.alloc(names.sync + "_async")
	}
	return names
}

var pyModuleReserved = map[string]bool{
	"asyncio": true, "ctypes": true, "weakref": true,
	"bool": true, "bytes": true, "bytearray": true, "dict": true,
	"float": true, "int": true, "isinstance": true, "len": true,
	"list": true, "memoryview": true, "range": true, "str": true,
	"tuple": true, "type": true,
}

func pythonWheelPlatform(goos, goarch string) string {
	arch := goarch
	switch goarch {
	case "amd64":
		arch = "x86_64"
	case "386":
		arch = "i686"
	case "arm":
		arch = "armv7l"
	case "loong64":
		arch = "loongarch64"
	}
	switch goos {
	case "linux":
		if goarch == "arm64" {
			return "linux_aarch64"
		}
		return "linux_" + arch
	case "darwin":
		if goarch == "arm64" {
			return "macosx_11_0_arm64"
		}
		return "macosx_11_0_" + arch
	case "windows":
		switch goarch {
		case "amd64":
			return "win_amd64"
		case "386":
			return "win32"
		case "arm64":
			return "win_arm64"
		}
	case "freebsd":
		return ""
	}
	if goos == "" || goarch == "" {
		return ""
	}
	return strings.NewReplacer("-", "_", ".", "_").Replace(goos + "_" + arch)
}

func generatePythonBindings(s *nativeSchema) *pythonArtifacts {
	return generatePythonBindingsForWheelTag(s, "")
}

func generatePythonBindingsForTarget(s *nativeSchema, goos, goarch string) *pythonArtifacts {
	return generatePythonBindingsForWheelTag(s, pythonWheelPlatform(goos, goarch))
}

func generatePythonBindingsForWheelTag(s *nativeSchema, platformTag string) *pythonArtifacts {
	pkgDir := pyIdent(s.CPrefix)
	g := &pyGen{
		s:            s,
		p:            s.CPrefix,
		pkgDir:       pkgDir,
		platformTag:  platformTag,
		codecIDs:     map[string]int{},
		typeNames:    map[pyTypeKey]string{},
		variantNames: map[*unionVariant]string{},
		moduleNames:  newPyNameAllocator(pyModuleReserved),
		usedTypes:    map[string]bool{},
	}
	for _, sd := range s.Structs {
		name := g.allocTypeName(sd.Name, sd.Named)
		g.usedTypes[name] = true
	}
	for _, ud := range s.Unions {
		name := g.allocTypeName(ud.Name, ud.Named)
		g.usedTypes[name] = true
	}
	for _, hd := range s.Handles {
		name := g.allocTypeName(hd.Name, hd.Named)
		g.usedTypes[name] = true
	}
	for _, ud := range s.Unions {
		if g.unionUsesDirectStructs(ud) {
			continue
		}
		uName := g.pyUnionName(ud)
		for _, v := range ud.Variants {
			base := fmt.Sprintf("%s_%s", uName, pyTypeIdent(v.Name))
			name := g.moduleNames.alloc(base)
			g.variantNames[v] = name
			g.usedTypes[name] = true
		}
	}

	for _, name := range []string{"LogosError", "GoError", "GoPanicError", "InvalidHandleError", "WireError", "CancelToken", "Stream"} {
		if !g.usedTypes[name] {
			g.exports = append(g.exports, name)
		}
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

	setupPy := []byte(nil)
	if g.platformTag != "" {
		setupPy = []byte(g.renderSetupPy())
	}
	return &pythonArtifacts{
		PkgDir:        pkgDir,
		PyProjectToml: []byte(g.renderPyProject()),
		SetupPy:       setupPy,
		InitPy:        []byte(g.renderInitPy()),
		FfiPy:         []byte(g.renderFfiPy()),
		PyTyped:       []byte(""),
	}
}

type pyTypeKey struct {
	named *types.Named
	name  string
}

func keyPyType(name string, named *types.Named) pyTypeKey {
	if named != nil {
		return pyTypeKey{named: named}
	}
	return pyTypeKey{name: name}
}

func (g *pyGen) allocTypeName(name string, named *types.Named) string {
	allocated := g.moduleNames.alloc(pyTypeIdent(name))
	g.typeNames[keyPyType(name, named)] = allocated
	return allocated
}

func (g *pyGen) pyTypeName(name string, named *types.Named) string {
	if allocated := g.typeNames[keyPyType(name, named)]; allocated != "" {
		return allocated
	}
	return pyTypeIdent(name)
}

func (g *pyGen) pyStructName(sd *structDef) string {
	return g.pyTypeName(sd.Name, sd.Named)
}

func (g *pyGen) pyUnionName(ud *unionDef) string {
	return g.pyTypeName(ud.Name, ud.Named)
}

func (g *pyGen) pyHandleName(hd *handleDef) string {
	return g.pyTypeName(hd.Name, hd.Named)
}

func (g *pyGen) pyUnionVariantName(ud *unionDef, v *unionVariant) string {
	if name := g.variantNames[v]; name != "" {
		return name
	}
	return fmt.Sprintf("%s_%s", g.pyUnionName(ud), pyTypeIdent(v.Name))
}

func (g *pyGen) unionUsesDirectStructs(ud *unionDef) bool {
	seen := map[string]bool{}
	for _, v := range ud.Variants {
		if v.Type.Kind != kindStruct {
			return false
		}
		stName := g.pyStructName(v.Type.Struct)
		if seen[stName] {
			return false
		}
		seen[stName] = true
	}
	return true
}

func (g *pyGen) pyTypeAnnotation(t *bindType, isParam bool) string {
	switch t.Kind {
	case kindBool:
		return "bool"
	case kindInt8, kindInt16, kindInt32, kindInt64, kindInt,
		kindUint8, kindUint16, kindUint32, kindUint64, kindUint:
		return "int"
	case kindFloat32, kindFloat64:
		return "float"
	case kindString:
		return "str"
	case kindBytes:
		if isParam {
			return "bytes | bytearray | memoryview"
		}
		return "bytes"
	case kindNonNilPtr:
		return g.pyTypeAnnotation(t.Elem, isParam)
	case kindStruct:
		return g.pyStructName(t.Struct)
	case kindUnion:
		return g.pyUnionName(t.Union)
	case kindHandle:
		hName := g.pyHandleName(t.Handle)
		if t.Nullable {
			return hName + " | None"
		}
		return hName
	case kindSlice:
		if isParam {
			return "Sequence[" + g.pyTypeAnnotation(t.Elem, false) + "]"
		}
		return "list[" + g.pyTypeAnnotation(t.Elem, false) + "]"
	case kindArray:
		if isParam {
			return "Sequence[" + g.pyTypeAnnotation(t.Elem, false) + "]"
		}
		return "tuple[" + g.pyTypeAnnotation(t.Elem, false) + ", ...]"
	case kindMap:
		if isParam {
			return fmt.Sprintf("Mapping[%s, %s]", g.pyTypeAnnotation(t.MapKey, false), g.pyTypeAnnotation(t.Elem, false))
		}
		return fmt.Sprintf("dict[%s, %s]", g.pyTypeAnnotation(t.MapKey, false), g.pyTypeAnnotation(t.Elem, false))
	case kindOption:
		return g.pyTypeAnnotation(t.Elem, isParam) + " | None"
	}
	return "Any"
}

func (g *pyGen) pyReturnAnnotation(op *bindFunc) string {
	if op.Stream != nil {
		return fmt.Sprintf("_ffi.Stream[%s]", g.pyTypeAnnotation(op.Stream.Elem, false))
	}
	switch len(op.Results) {
	case 0:
		return "None"
	case 1:
		return g.pyTypeAnnotation(op.Results[0], false)
	default:
		parts := make([]string, len(op.Results))
		for i, rt := range op.Results {
			parts[i] = g.pyTypeAnnotation(rt, false)
		}
		return "tuple[" + strings.Join(parts, ", ") + "]"
	}
}

func (g *pyGen) fastCtypesType(t *bindType) string {
	switch t.Kind {
	case kindBool, kindUint8:
		return "ctypes.c_uint8"
	case kindInt8:
		return "ctypes.c_int8"
	case kindInt16:
		return "ctypes.c_int16"
	case kindUint16:
		return "ctypes.c_uint16"
	case kindInt32:
		return "ctypes.c_int32"
	case kindUint32:
		return "ctypes.c_uint32"
	case kindInt64, kindInt:
		return "ctypes.c_int64"
	case kindUint64, kindUint, kindHandle:
		return "ctypes.c_uint64"
	case kindFloat32:
		return "ctypes.c_float"
	case kindFloat64:
		return "ctypes.c_double"
	}
	return "ctypes.c_uint64"
}

func (g *pyGen) emitStruct(sd *structDef) {
	stName := g.pyStructName(sd)
	g.exports = append(g.exports, stName)
	rawF := make([]string, len(sd.Fields))
	for i, f := range sd.Fields {
		rawF[i] = f.Name
	}
	fNames := uniquePyIdents(rawF, nil)
	fmt.Fprintf(&g.typeDefs, "@dataclass(slots=True)\nclass %s:\n", stName)
	if len(sd.Fields) == 0 {
		g.typeDefs.WriteString("    pass\n\n")
		return
	}
	for i, f := range sd.Fields {
		fmt.Fprintf(&g.typeDefs, "    %s: %s\n", fNames[i], g.pyTypeAnnotation(f.Type, false))
	}
	g.typeDefs.WriteByte('\n')
}

func (g *pyGen) emitUnion(ud *unionDef) {
	uName := g.pyUnionName(ud)
	g.exports = append(g.exports, uName)
	if g.unionUsesDirectStructs(ud) {
		var parts []string
		for _, v := range ud.Variants {
			parts = append(parts, g.pyStructName(v.Type.Struct))
		}
		fmt.Fprintf(&g.typeDefs, "%s: TypeAlias = %s\n\n", uName, strings.Join(parts, " | "))
		return
	}
	var parts []string
	for _, v := range ud.Variants {
		wName := g.pyUnionVariantName(ud, v)
		g.exports = append(g.exports, wName)
		fmt.Fprintf(&g.typeDefs, "@dataclass(slots=True)\nclass %s:\n    value: %s\n\n", wName, g.pyTypeAnnotation(v.Type, false))
		parts = append(parts, wName)
	}
	fmt.Fprintf(&g.typeDefs, "%s: TypeAlias = %s\n\n", uName, strings.Join(parts, " | "))
}

func (g *pyGen) ensurePyCodec(t *bindType) int {
	if t.Kind == kindNonNilPtr {
		return g.ensurePyCodec(t.Elem)
	}
	if id, ok := g.codecIDs[t.Key]; ok {
		return id
	}
	id := len(g.codecIDs)
	g.codecIDs[t.Key] = id

	encBody, decBody := g.pyCodecBodies(t)
	fmt.Fprintf(&g.codecDefs, "\ndef _enc_%d(w: _ffi.WireWriter, v: Any) -> None:\n%s\n", id, encBody)
	fmt.Fprintf(&g.codecDefs, "\ndef _dec_%d(r: _ffi.WireReader) -> Any:\n%s\n", id, decBody)
	return id
}

func (g *pyGen) pyCodecBodies(t *bindType) (string, string) {
	switch t.Kind {
	case kindBool:
		return "    w.u8(1 if bool(v) else 0)", "    return r.bool()"
	case kindInt8:
		return "    w.i8(int(v))", "    return r.i8()"
	case kindUint8:
		return "    w.u8(int(v))", "    return r.u8()"
	case kindInt16:
		return "    w.i16(int(v))", "    return r.i16()"
	case kindUint16:
		return "    w.u16(int(v))", "    return r.u16()"
	case kindInt32:
		return "    w.i32(int(v))", "    return r.i32()"
	case kindUint32:
		return "    w.u32(int(v))", "    return r.u32()"
	case kindInt64, kindInt:
		return "    w.i64(int(v))", "    return r.i64()"
	case kindUint64, kindUint:
		return "    w.u64(int(v))", "    return r.u64()"
	case kindFloat32:
		return "    w.f32(float(v))", "    return r.f32()"
	case kindFloat64:
		return "    w.f64(float(v))", "    return r.f64()"
	case kindString:
		return "    w.string(v)", "    return r.string()"
	case kindBytes:
		return "    w.bytes_blob(v)", "    return r.bytes_blob()"
	case kindHandle:
		hName := g.pyHandleName(t.Handle)
		if t.Nullable {
			return "    w.u64(0 if v is None else v.raw_id)",
				fmt.Sprintf("    hid = r.u64()\n    return None if hid == 0 else %s._from_raw(hid)", hName)
		}
		return "    if v is None or v.raw_id == 0:\n        raise _ffi.InvalidHandleError('invalid or closed handle')\n    w.u64(v.raw_id)",
			fmt.Sprintf("    hid = r.u64()\n    if hid == 0:\n        raise _ffi.WireError('unexpected zero handle id')\n    return %s._from_raw(hid)", hName)
	case kindSlice:
		switch t.Elem.Kind {
		case kindBool:
			return "    w.bool_slice(v)", "    return r.bool_slice()"
		case kindInt8:
			return "    w.pack_slice('b', v)", "    return r.unpack_slice('b', 1)"
		case kindUint8:
			return "    w.pack_slice('B', v)", "    return r.unpack_slice('B', 1)"
		case kindInt16:
			return "    w.pack_slice('h', v)", "    return r.unpack_slice('h', 2)"
		case kindUint16:
			return "    w.pack_slice('H', v)", "    return r.unpack_slice('H', 2)"
		case kindInt32:
			return "    w.pack_slice('i', v)", "    return r.unpack_slice('i', 4)"
		case kindUint32:
			return "    w.pack_slice('I', v)", "    return r.unpack_slice('I', 4)"
		case kindInt64, kindInt:
			return "    w.pack_slice('q', v)", "    return r.unpack_slice('q', 8)"
		case kindUint64, kindUint:
			return "    w.pack_slice('Q', v)", "    return r.unpack_slice('Q', 8)"
		case kindFloat32:
			return "    w.pack_slice('f', v)", "    return r.unpack_slice('f', 4)"
		case kindFloat64:
			return "    w.pack_slice('d', v)", "    return r.unpack_slice('d', 8)"
		}
		eid := g.ensurePyCodec(t.Elem)
		enc := fmt.Sprintf("    items = list(v)\n    w.count(len(items))\n    for item in items:\n        _enc_%d(w, item)", eid)
		dec := fmt.Sprintf("    n = r.count(%d)\n    return [_dec_%d(r) for _ in range(n)]", minWireSize(t.Elem), eid)
		return enc, dec
	case kindArray:
		if t.Elem.Kind == kindUint8 {
			enc := fmt.Sprintf("    raw = bytes(v)\n    if len(raw) != %d:\n        raise _ffi.WireError('expected array of length %d')\n    w.raw_bytes(raw)", t.ArrayLen, t.ArrayLen)
			dec := fmt.Sprintf("    return tuple(r.take(%d))", t.ArrayLen)
			return enc, dec
		}
		eid := g.ensurePyCodec(t.Elem)
		enc := fmt.Sprintf("    items = list(v)\n    if len(items) != %d:\n        raise _ffi.WireError('expected array of length %d')\n    for item in items:\n        _enc_%d(w, item)", t.ArrayLen, t.ArrayLen, eid)
		dec := fmt.Sprintf("    return tuple(_dec_%d(r) for _ in range(%d))", eid, t.ArrayLen)
		return enc, dec
	case kindMap:
		kid := g.ensurePyCodec(t.MapKey)
		vid := g.ensurePyCodec(t.Elem)
		enc := fmt.Sprintf("    w.count(len(v))\n    for k, val in v.items():\n        _enc_%d(w, k)\n        _enc_%d(w, val)", kid, vid)
		dec := fmt.Sprintf("    n = r.count(%d)\n    out: dict[Any, Any] = {}\n    for _ in range(n):\n        k = _dec_%d(r)\n        out[k] = _dec_%d(r)\n    return out", minWireSize(t.MapKey)+minWireSize(t.Elem), kid, vid)
		return enc, dec
	case kindOption:
		eid := g.ensurePyCodec(t.Elem)
		enc := fmt.Sprintf("    if v is None:\n        w.u8(0)\n    else:\n        w.u8(1)\n        _enc_%d(w, v)", eid)
		dec := fmt.Sprintf("    tag = r.u8()\n    if tag == 0:\n        return None\n    if tag != 1:\n        raise _ffi.WireError('invalid option tag')\n    return _dec_%d(r)", eid)
		return enc, dec
	case kindStruct:
		stName := g.pyStructName(t.Struct)
		if len(t.Struct.Fields) == 0 {
			return "    return None", fmt.Sprintf("    return %s()", stName)
		}
		rawF := make([]string, len(t.Struct.Fields))
		for i, f := range t.Struct.Fields {
			rawF[i] = f.Name
		}
		fNames := uniquePyIdents(rawF, nil)
		var enc, decArgs strings.Builder
		for i, f := range t.Struct.Fields {
			fid := g.ensurePyCodec(f.Type)
			fmt.Fprintf(&enc, "    _enc_%d(w, v.%s)\n", fid, fNames[i])
			if i > 0 {
				decArgs.WriteString(", ")
			}
			fmt.Fprintf(&decArgs, "_dec_%d(r)", fid)
		}
		return strings.TrimSuffix(enc.String(), "\n"),
			fmt.Sprintf("    return %s(%s)", stName, decArgs.String())
	case kindUnion:
		uName := g.pyUnionName(t.Union)
		direct := g.unionUsesDirectStructs(t.Union)
		var enc, dec strings.Builder
		dec.WriteString("    tag = r.u32()\n")
		for i, v := range t.Union.Variants {
			vid := g.ensurePyCodec(v.Type)
			kw := "if"
			if i > 0 {
				kw = "elif"
			}
			if direct {
				stName := g.pyStructName(v.Type.Struct)
				fmt.Fprintf(&enc, "    %s isinstance(v, %s):\n        w.u32(%d)\n        _enc_%d(w, v)\n", kw, stName, i+1, vid)
				fmt.Fprintf(&dec, "    %s tag == %d:\n        return _dec_%d(r)\n", kw, i+1, vid)
			} else {
				wName := g.pyUnionVariantName(t.Union, v)
				fmt.Fprintf(&enc, "    %s isinstance(v, %s):\n        w.u32(%d)\n        _enc_%d(w, v.value)\n", kw, wName, i+1, vid)
				fmt.Fprintf(&dec, "    %s tag == %d:\n        return %s(_dec_%d(r))\n", kw, i+1, wName, vid)
			}
		}
		fmt.Fprintf(&enc, "    else:\n        raise _ffi.WireError(f'unexpected %s variant: {type(v)!r}')", uName)
		fmt.Fprintf(&dec, "    raise _ffi.WireError(f'unknown %s union tag: {tag}')", uName)
		return enc.String(), dec.String()
	}
	return "    raise _ffi.WireError('unsupported type')", "    raise _ffi.WireError('unsupported type')"
}

func (g *pyGen) emitHandle(hd *handleDef) {
	hName := g.pyHandleName(hd)
	g.exports = append(g.exports, hName)
	reserved := map[string]bool{
		"raw_id":    true,
		"is_open":   true,
		"close":     true,
		"_from_raw": true,
	}
	methodNames := newPyNameAllocator(reserved)
	callNames := make([]pyCallableNames, len(hd.Methods))
	for i, m := range hd.Methods {
		callNames[i] = allocPyCallableNames(methodNames, m)
	}

	fmt.Fprintf(&g.apiDefs, `class %s:
    __slots__ = ("_id", "_finalizer", "__weakref__")

    def __init__(self, _raw_id: int) -> None:
        self._id = _raw_id
        self._finalizer = weakref.finalize(self, _ffi.release_handle_quiet, _raw_id, %d) if _raw_id != 0 else None

    @classmethod
    def _from_raw(cls, raw_id: int) -> %s:
        return cls(raw_id)

    @property
    def raw_id(self) -> int:
        return self._id

    @property
    def is_open(self) -> bool:
        return self._id != 0

    def __enter__(self) -> %s:
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        if self._id != 0:
            self.close()

    def close(self) -> None:
        cur = self._id
        self._id = 0
        if self._finalizer is not None:
            self._finalizer.detach()
            self._finalizer = None
        _ffi.release_handle(cur, %d)
`, hName, hd.TypeID, hName, hName, hd.TypeID)

	for i, m := range hd.Methods {
		g.emitCallable(&g.apiDefs, m, callNames[i], "    ")
	}
	g.apiDefs.WriteByte('\n')
}

func (g *pyGen) emitTopLevelFuncs() {
	for _, fn := range g.s.Funcs {
		names := allocPyCallableNames(g.moduleNames, fn)
		g.exports = append(g.exports, names.sync)
		if names.async != "" {
			g.exports = append(g.exports, names.async)
		}
		g.emitCallable(&g.apiDefs, fn, names, "")
	}
}

func (g *pyGen) emitCallable(dst *strings.Builder, op *bindFunc, names pyCallableNames, indent string) {
	rawP := make([]string, len(op.Params))
	for i, p := range op.Params {
		rawP[i] = p.Name
	}
	reserved := map[string]bool{
		"token": true, "w": true, "r": true, "payload": true, "res": true, "sid": true,
		"emsg": true, "elen": true, "fast_out": true, "st": true,
		"own_tok": true, "active_tok": true, "fut": true,
		"asyncio": true, "ctypes": true, "_ffi": true,
		"bool": true, "bytes": true, "bytearray": true, "dict": true,
		"float": true, "int": true, "len": true, "list": true,
		"memoryview": true, "range": true, "str": true, "tuple": true,
	}
	for i := range op.Results {
		reserved[fmt.Sprintf("r%d", i)] = true
	}
	if op.Recv == nil && names.async != "" {
		reserved[names.sync] = true
	}
	pNames := uniquePyIdents(rawP, reserved)
	fnName := names.sync

	var sigParts []string
	if op.Recv != nil {
		sigParts = append(sigParts, "self")
	}
	for i, p := range op.Params {
		sigParts = append(sigParts, fmt.Sprintf("%s: %s", pNames[i], g.pyTypeAnnotation(p.Type, true)))
	}
	if op.WithContext {
		sigParts = append(sigParts, "*, token: _ffi.CancelToken | None = None")
	}
	retAnn := g.pyReturnAnnotation(op)

	fmt.Fprintf(dst, "\n%sdef %s(%s) -> %s:\n", indent, fnName, strings.Join(sigParts, ", "), retAnn)
	if op.FastSym != "" {
		g.emitFastPyBody(dst, op, pNames, indent+"    ")
	} else if op.Stream != nil {
		g.emitStreamPyBody(dst, op, pNames, indent+"    ")
	} else {
		g.emitWirePyBody(dst, op, pNames, indent+"    ")
	}

	if op.Stream == nil {
		fmt.Fprintf(dst, "\n%sasync def %s(%s) -> %s:\n", indent, names.async, strings.Join(sigParts, ", "), retAnn)
		fwd := pNames
		targetCall := fnName
		if op.Recv != nil {
			targetCall = "self." + fnName
		}
		if op.WithContext {
			fmt.Fprintf(dst, "%s    own_tok = _ffi.CancelToken() if token is None else None\n", indent)
			fmt.Fprintf(dst, "%s    active_tok = token if token is not None else own_tok\n", indent)
			callKw := "token=active_tok"
			if len(fwd) > 0 {
				callKw = strings.Join(fwd, ", ") + ", " + callKw
			}
			fmt.Fprintf(dst, "%s    fut = asyncio.create_task(asyncio.to_thread(%s, %s))\n", indent, targetCall, callKw)
			fmt.Fprintf(dst, "%s    try:\n%s        return await asyncio.shield(fut)\n%s    except asyncio.CancelledError:\n%s        if active_tok is not None:\n%s            active_tok.cancel()\n%s        try:\n%s            await fut\n%s        except BaseException:\n%s            pass\n%s        raise\n%s    finally:\n%s        if own_tok is not None:\n%s            own_tok.close()\n",
				indent, indent, indent, indent, indent, indent, indent, indent, indent, indent, indent, indent, indent)
		} else {
			if len(fwd) > 0 {
				fmt.Fprintf(dst, "%s    return await asyncio.to_thread(%s, %s)\n", indent, targetCall, strings.Join(fwd, ", "))
			} else {
				fmt.Fprintf(dst, "%s    return await asyncio.to_thread(%s)\n", indent, targetCall)
			}
		}
	}
}

func (g *pyGen) emitFastPyBody(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	var argTypes []string
	var callExprs []string
	if op.Recv != nil {
		argTypes = append(argTypes, "ctypes.c_uint64")
		callExprs = append(callExprs, "self._id")
	}
	for i, p := range op.Params {
		argTypes = append(argTypes, g.fastCtypesType(p.Type))
		switch p.Type.Kind {
		case kindBool:
			callExprs = append(callExprs, fmt.Sprintf("(1 if %s else 0)", pNames[i]))
		case kindHandle:
			if p.Type.Nullable {
				callExprs = append(callExprs, fmt.Sprintf("(0 if %s is None else %s.raw_id)", pNames[i], pNames[i]))
			} else {
				callExprs = append(callExprs, fmt.Sprintf("%s.raw_id", pNames[i]))
			}
		case kindFloat32, kindFloat64:
			callExprs = append(callExprs, fmt.Sprintf("float(%s)", pNames[i]))
		case kindInt8:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, -128, 127)", pNames[i]))
		case kindUint8:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, 0, 255)", pNames[i]))
		case kindInt16:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, -32768, 32767)", pNames[i]))
		case kindUint16:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, 0, 65535)", pNames[i]))
		case kindInt32:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, -2147483648, 2147483647)", pNames[i]))
		case kindUint32:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, 0, 4294967295)", pNames[i]))
		case kindInt64, kindInt:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, -9223372036854775808, 9223372036854775807)", pNames[i]))
		case kindUint64, kindUint:
			callExprs = append(callExprs, fmt.Sprintf("_ffi.check_int(%s, 0, 18446744073709551615)", pNames[i]))
		default:
			callExprs = append(callExprs, fmt.Sprintf("int(%s)", pNames[i]))
		}
	}
	if len(op.Results) == 1 {
		argTypes = append(argTypes, fmt.Sprintf("ctypes.POINTER(%s)", g.fastCtypesType(op.Results[0])))
		callExprs = append(callExprs, "ctypes.byref(fast_out)")
	}
	argTypes = append(argTypes, "ctypes.POINTER(ctypes.c_void_p)", "ctypes.POINTER(ctypes.c_size_t)")
	callExprs = append(callExprs, "ctypes.byref(emsg)", "ctypes.byref(elen)")

	fmt.Fprintf(&g.fastSetup, "_bind(%q, [%s], ctypes.c_int32)\n", op.FastSym, strings.Join(argTypes, ", "))

	fmt.Fprintf(dst, "%semsg = ctypes.c_void_p()\n%selen = ctypes.c_size_t()\n", ind, ind)
	if len(op.Results) == 1 {
		fmt.Fprintf(dst, "%sfast_out = %s()\n", ind, g.fastCtypesType(op.Results[0]))
	}
	fmt.Fprintf(dst, "%sst = _ffi.LIB.%s(%s)\n", ind, op.FastSym, strings.Join(callExprs, ", "))
	fmt.Fprintf(dst, "%sif st != 0:\n%s    raise _ffi.take_c_error(st, emsg, elen)\n", ind, ind)
	if len(op.Results) == 0 {
		fmt.Fprintf(dst, "%sreturn None\n", ind)
		return
	}
	rt := op.Results[0]
	switch rt.Kind {
	case kindBool:
		fmt.Fprintf(dst, "%sreturn bool(fast_out.value != 0)\n", ind)
	case kindHandle:
		hName := g.pyHandleName(rt.Handle)
		if rt.Nullable {
			fmt.Fprintf(dst, "%sreturn None if fast_out.value == 0 else %s._from_raw(int(fast_out.value))\n", ind, hName)
		} else {
			fmt.Fprintf(dst, "%sreturn %s._from_raw(int(fast_out.value))\n", ind, hName)
		}
	case kindFloat32, kindFloat64:
		fmt.Fprintf(dst, "%sreturn float(fast_out.value)\n", ind)
	default:
		fmt.Fprintf(dst, "%sreturn int(fast_out.value)\n", ind)
	}
}

func (g *pyGen) emitWirePyBody(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	fmt.Fprintf(dst, "%sw = _ffi.WireWriter()\n", ind)
	if op.Recv != nil {
		fmt.Fprintf(dst, "%sw.u64(self._id)\n", ind)
	}
	for i, p := range op.Params {
		cid := g.ensurePyCodec(p.Type)
		fmt.Fprintf(dst, "%s_enc_%d(w, %s)\n", ind, cid, pNames[i])
	}
	tokExpr := "0"
	if op.WithContext {
		tokExpr = "_ffi.cancel_token_id(token)"
	}
	fmt.Fprintf(dst, "%spayload = _ffi.wire_call(%d, %s, w.finish())\n", ind, op.OpID, tokExpr)
	if len(op.Results) == 0 {
		fmt.Fprintf(dst, "%sreturn None\n", ind)
		return
	}
	fmt.Fprintf(dst, "%sr = _ffi.WireReader(payload)\n", ind)
	if len(op.Results) == 1 {
		rcid := g.ensurePyCodec(op.Results[0])
		fmt.Fprintf(dst, "%sres = _dec_%d(r)\n%sr.ensure_end()\n%sreturn res\n", ind, rcid, ind, ind)
		return
	}
	var resVars []string
	for i, rt := range op.Results {
		rcid := g.ensurePyCodec(rt)
		v := fmt.Sprintf("r%d", i)
		resVars = append(resVars, v)
		fmt.Fprintf(dst, "%s%s = _dec_%d(r)\n", ind, v, rcid)
	}
	fmt.Fprintf(dst, "%sr.ensure_end()\n%sreturn (%s)\n", ind, ind, strings.Join(resVars, ", "))
}

func (g *pyGen) emitStreamPyBody(dst *strings.Builder, op *bindFunc, pNames []string, ind string) {
	ecid := g.ensurePyCodec(op.Stream.Elem)
	fmt.Fprintf(dst, "%sw = _ffi.WireWriter()\n", ind)
	if op.Recv != nil {
		fmt.Fprintf(dst, "%sw.u64(self._id)\n", ind)
	}
	for i, p := range op.Params {
		cid := g.ensurePyCodec(p.Type)
		fmt.Fprintf(dst, "%s_enc_%d(w, %s)\n", ind, cid, pNames[i])
	}
	tokExpr := "0"
	if op.WithContext {
		tokExpr = "_ffi.cancel_token_id(token)"
	}
	fmt.Fprintf(dst, "%spayload = _ffi.wire_call(%d, %s, w.finish())\n%sr = _ffi.WireReader(payload)\n%ssid = r.u64()\n%sr.ensure_end()\n%sreturn _ffi.Stream(sid, _dec_%d)\n",
		ind, op.OpID, tokExpr, ind, ind, ind, ind, ecid)
}

func (g *pyGen) renderPyProject() string {
	distName := strings.Trim(strings.ReplaceAll(g.pkgDir, "_", "-"), "-")
	packageData := fmt.Sprintf("%q = [\"py.typed\"]", g.pkgDir)
	if g.platformTag != "" {
		packageData = fmt.Sprintf("%q = [\"*.so\", \"*.dylib\", \"*.dll\", \"py.typed\"]", g.pkgDir)
	}
	return fmt.Sprintf(`# Code generated by logos bind. DO NOT EDIT.
[build-system]
requires = ["setuptools>=61.0", "wheel"]
build-backend = "setuptools.build_meta"

[project]
name = %q
version = "0.1.0"
description = %q
requires-python = ">=3.10"

[tool.setuptools.packages.find]
where = ["."]
include = [%q]

[tool.setuptools.package-data]
%s
`, distName, "LoGOs Python bindings for "+g.s.ImportPath, g.pkgDir, packageData)
}

func (g *pyGen) renderSetupPy() string {
	return fmt.Sprintf(`# Code generated by logos bind. DO NOT EDIT.
from setuptools import setup

try:
    from wheel.bdist_wheel import bdist_wheel
except ImportError:  # setuptools >= 70
    from setuptools.command.bdist_wheel import bdist_wheel


class _logos_bdist_wheel(bdist_wheel):
    def get_tag(self):
        python, abi, _plat = super().get_tag()
        return python, abi, %q


setup(cmdclass={"bdist_wheel": _logos_bdist_wheel})
`, g.platformTag)
}

func (g *pyGen) renderFfiPy() string {
	envVar := "LOGOS_" + strings.ToUpper(g.p) + "_LIB"
	tmpl := `# Code generated by logos bind. DO NOT EDIT.
"""LoGOs Python bindings.

Go strings are exposed as UTF-8 Python str values. Go strings are byte
sequences and need not be UTF-8; if the Go library returns non-UTF-8 string
bytes, this package raises WireError instead of lossy conversion.
"""
from __future__ import annotations

import asyncio
import ctypes
import os
from pathlib import Path
import struct
import sys
import threading
from typing import Any, Callable, Generic, Iterator, TypeVar
import weakref

T = TypeVar("T")

_U16 = struct.Struct("<H")
_I16 = struct.Struct("<h")
_U32 = struct.Struct("<I")
_I32 = struct.Struct("<i")
_U64 = struct.Struct("<Q")
_I64 = struct.Struct("<q")
_F32 = struct.Struct("<f")
_F64 = struct.Struct("<d")


class LogosError(RuntimeError):
    def __init__(self, code: int, message: str) -> None:
        super().__init__(message)
        self.code = code


class GoError(LogosError):
    def __init__(self, message: str) -> None:
        super().__init__(1, message)


class GoPanicError(LogosError):
    def __init__(self, message: str) -> None:
        super().__init__(2, message)


class InvalidHandleError(LogosError):
    def __init__(self, message: str) -> None:
        super().__init__(3, message)


class WireError(LogosError):
    def __init__(self, message: str) -> None:
        super().__init__(4, message)


def error_from_code(code: int, msg: str) -> LogosError:
    if code == 1:
        return GoError(msg)
    if code == 2:
        return GoPanicError(msg)
    if code == 3:
        return InvalidHandleError(msg)
    return WireError(msg)


def check_int(value: int, minimum: int, maximum: int) -> int:
    v = int(value)
    if v < minimum or v > maximum:
        raise WireError("integer argument out of range")
    return v


def _load_library() -> ctypes.CDLL:
    override = os.environ.get("__ENV_VAR__")
    if override:
        return ctypes.CDLL(override)
    here = Path(__file__).resolve().parent
    if sys.platform == "win32":
        names = ["__LIB__.dll", "lib__LIB__.dll"]
    elif sys.platform == "darwin":
        names = ["lib__LIB__.dylib", "lib__LIB__.so"]
    else:
        names = ["lib__LIB__.so"]
    for name in names:
        cand = here / name
        if cand.exists():
            return ctypes.CDLL(str(cand))
    raise OSError(
        f"LoGOs native shared library not found in {here} (set __ENV_VAR__ to override)"
    )


LIB = _load_library()


def _bind(sym: str, argtypes: list[Any], restype: Any) -> Any:
    fn = getattr(LIB, sym)
    fn.argtypes = argtypes
    fn.restype = restype
    return fn


_fn_free = _bind("__CPREFIX___free", [ctypes.c_void_p], None)
_fn_handle_release = _bind(
    "__CPREFIX___handle_release",
    [
        ctypes.c_uint64,
        ctypes.c_int32,
        ctypes.POINTER(ctypes.c_void_p),
        ctypes.POINTER(ctypes.c_size_t),
    ],
    ctypes.c_int32,
)
_fn_token_new = _bind("__CPREFIX___token_new", [], ctypes.c_uint64)
_fn_token_cancel = _bind("__CPREFIX___token_cancel", [ctypes.c_uint64], None)
_fn_token_close = _bind("__CPREFIX___token_close", [ctypes.c_uint64], None)
_fn_stream_next = _bind(
    "__CPREFIX___stream_next",
    [
        ctypes.c_uint64,
        ctypes.c_void_p,
        ctypes.c_size_t,
        ctypes.POINTER(ctypes.c_void_p),
        ctypes.POINTER(ctypes.c_size_t),
        ctypes.POINTER(ctypes.c_uint8),
    ],
    ctypes.c_int32,
)
_fn_stream_close = _bind("__CPREFIX___stream_close", [ctypes.c_uint64], ctypes.c_int32)
_fn_call = _bind(
    "__CPREFIX___call",
    [
        ctypes.c_int32,
        ctypes.c_uint64,
        ctypes.c_void_p,
        ctypes.c_size_t,
        ctypes.c_void_p,
        ctypes.c_size_t,
        ctypes.POINTER(ctypes.c_void_p),
        ctypes.POINTER(ctypes.c_size_t),
    ],
    ctypes.c_int32,
)
__FAST_SETUP__

_TLS = threading.local()
_SCRATCH_CAP = 1024


def _scratch() -> tuple[ctypes.Array[ctypes.c_uint8], int]:
    buf = getattr(_TLS, "scratch", None)
    if buf is None:
        buf = (ctypes.c_uint8 * _SCRATCH_CAP)()
        _TLS.scratch = buf
        _TLS.addr = ctypes.addressof(buf)
    return buf, _TLS.addr


def take_c_error(code: int, ptr: ctypes.c_void_p, length: ctypes.c_size_t) -> LogosError:
    msg = ""
    if ptr.value:
        try:
            if length.value:
                msg = ctypes.string_at(ptr.value, length.value).decode("utf-8", "replace")
        finally:
            _fn_free(ptr)
    return error_from_code(code, msg)


def _take_out_bytes(ptr: ctypes.c_void_p, length: ctypes.c_size_t, scratch_addr: int) -> bytes:
    if not ptr.value or length.value == 0:
        if ptr.value and ptr.value != scratch_addr:
            _fn_free(ptr)
        return b""
    try:
        return ctypes.string_at(ptr.value, length.value)
    finally:
        if ptr.value != scratch_addr:
            _fn_free(ptr)


def release_handle(raw_id: int, type_id: int) -> None:
    emsg = ctypes.c_void_p()
    elen = ctypes.c_size_t()
    st = _fn_handle_release(raw_id, type_id, ctypes.byref(emsg), ctypes.byref(elen))
    if st != 0:
        raise take_c_error(st, emsg, elen)


def release_handle_quiet(raw_id: int, type_id: int) -> None:
    if raw_id == 0:
        return
    emsg = ctypes.c_void_p()
    elen = ctypes.c_size_t()
    st = _fn_handle_release(raw_id, type_id, ctypes.byref(emsg), ctypes.byref(elen))
    if st != 0 and emsg.value:
        _fn_free(emsg)


def wire_call(op: int, token: int, payload: bytes | bytearray | memoryview) -> bytes:
    _, scratch_addr = _scratch()
    out_ptr = ctypes.c_void_p()
    out_len = ctypes.c_size_t()
    n = len(payload)
    if n == 0:
        in_addr = 0
        keepalive: Any = None
    elif isinstance(payload, bytes):
        in_addr = ctypes.cast(ctypes.c_char_p(payload), ctypes.c_void_p).value or 0
        keepalive = payload
    else:
        mv = payload if isinstance(payload, memoryview) else memoryview(payload)
        c_buf = (ctypes.c_uint8 * n).from_buffer(mv)
        in_addr = ctypes.addressof(c_buf)
        keepalive = (mv, c_buf)
    st = _fn_call(
        op,
        token,
        in_addr,
        n,
        scratch_addr,
        _SCRATCH_CAP,
        ctypes.byref(out_ptr),
        ctypes.byref(out_len),
    )
    _ = keepalive
    raw = _take_out_bytes(out_ptr, out_len, scratch_addr)
    if st != 0:
        raise error_from_code(st, raw.decode("utf-8", "replace"))
    return raw


class WireWriter:
    __slots__ = ("_b",)

    def __init__(self) -> None:
        self._b = bytearray()

    def finish(self) -> bytearray:
        return self._b

    def raw_bytes(self, b: bytes | bytearray | memoryview) -> None:
        self._b.extend(b)

    def u8(self, v: int) -> None:
        if v < 0 or v > 255:
            raise WireError("uint8 out of range")
        self._b.append(v)

    def i8(self, v: int) -> None:
        if v < -128 or v > 127:
            raise WireError("int8 out of range")
        self._b.append(v & 0xFF)

    def u16(self, v: int) -> None:
        self._b.extend(_U16.pack(v))

    def i16(self, v: int) -> None:
        self._b.extend(_I16.pack(v))

    def u32(self, v: int) -> None:
        self._b.extend(_U32.pack(v))

    def i32(self, v: int) -> None:
        self._b.extend(_I32.pack(v))

    def u64(self, v: int) -> None:
        self._b.extend(_U64.pack(v))

    def i64(self, v: int) -> None:
        self._b.extend(_I64.pack(v))

    def f32(self, v: float) -> None:
        self._b.extend(_F32.pack(v))

    def f64(self, v: float) -> None:
        self._b.extend(_F64.pack(v))

    def count(self, n: int) -> None:
        if n < 0 or n > 0x7FFFFFFF:
            raise WireError("collection length out of range")
        self._b.extend(_U32.pack(n))

    def string(self, s: str) -> None:
        enc = s.encode("utf-8")
        self.count(len(enc))
        self._b.extend(enc)

    def bytes_blob(self, b: bytes | bytearray | memoryview) -> None:
        if isinstance(b, memoryview):
            b = b.tobytes()
        self.count(len(b))
        self._b.extend(b)

    def bool_slice(self, items: Any) -> None:
        seq = items if isinstance(items, (list, tuple)) else list(items)
        n = len(seq)
        self.count(n)
        if n:
            self._b.extend(1 if x else 0 for x in seq)

    def pack_slice(self, fmt: str, items: Any) -> None:
        seq = items if isinstance(items, (list, tuple)) else list(items)
        n = len(seq)
        self.count(n)
        if not n:
            return
        try:
            self._b.extend(struct.pack(f"<{n}{fmt}", *seq))
        except TypeError:
            conv = [float(x) for x in seq] if fmt in ("f", "d") else [int(x) for x in seq]
            try:
                self._b.extend(struct.pack(f"<{n}{fmt}", *conv))
            except struct.error as exc:
                raise WireError("numeric slice item out of range") from exc
        except struct.error as exc:
            raise WireError("numeric slice item out of range") from exc


class WireReader:
    __slots__ = ("_mv", "_off", "_len")

    def __init__(self, data: bytes) -> None:
        self._mv = memoryview(data)
        self._off = 0
        self._len = len(data)

    def ensure_end(self) -> None:
        if self._off != self._len:
            raise WireError("trailing bytes in wire payload")

    def take(self, n: int) -> memoryview:
        end = self._off + n
        if end > self._len:
            raise WireError("truncated wire payload")
        chunk = self._mv[self._off : end]
        self._off = end
        return chunk

    def u8(self) -> int:
        if self._off + 1 > self._len:
            raise WireError("truncated u8")
        v = self._mv[self._off]
        self._off += 1
        return v

    def bool(self) -> bool:
        b = self.u8()
        if b > 1:
            raise WireError("invalid bool byte")
        return b == 1

    def i8(self) -> int:
        b = self.u8()
        return b - 256 if b >= 128 else b

    def u16(self) -> int:
        if self._off + 2 > self._len:
            raise WireError("truncated u16")
        (v,) = _U16.unpack_from(self._mv, self._off)
        self._off += 2
        return v

    def i16(self) -> int:
        if self._off + 2 > self._len:
            raise WireError("truncated i16")
        (v,) = _I16.unpack_from(self._mv, self._off)
        self._off += 2
        return v

    def u32(self) -> int:
        if self._off + 4 > self._len:
            raise WireError("truncated u32")
        (v,) = _U32.unpack_from(self._mv, self._off)
        self._off += 4
        return v

    def i32(self) -> int:
        if self._off + 4 > self._len:
            raise WireError("truncated i32")
        (v,) = _I32.unpack_from(self._mv, self._off)
        self._off += 4
        return v

    def u64(self) -> int:
        if self._off + 8 > self._len:
            raise WireError("truncated u64")
        (v,) = _U64.unpack_from(self._mv, self._off)
        self._off += 8
        return v

    def i64(self) -> int:
        if self._off + 8 > self._len:
            raise WireError("truncated i64")
        (v,) = _I64.unpack_from(self._mv, self._off)
        self._off += 8
        return v

    def f32(self) -> float:
        if self._off + 4 > self._len:
            raise WireError("truncated f32")
        (v,) = _F32.unpack_from(self._mv, self._off)
        self._off += 4
        return v

    def f64(self) -> float:
        if self._off + 8 > self._len:
            raise WireError("truncated f64")
        (v,) = _F64.unpack_from(self._mv, self._off)
        self._off += 8
        return v

    def count(self, min_elem_bytes: int) -> int:
        n = self.u32()
        if n > 0x7FFFFFFF or (n > (self._len - self._off) // min_elem_bytes if min_elem_bytes > 0 else n > 1048576):
            raise WireError("invalid collection length")
        return n

    def bool_slice(self) -> list[bool]:
        n = self.count(1)
        if n == 0:
            return []
        raw = bytes(self.take(n))
        if max(raw) > 1:
            raise WireError("invalid bool byte")
        return [b == 1 for b in raw]

    def unpack_slice(self, fmt: str, elem_size: int) -> list[Any]:
        n = self.count(elem_size)
        if n == 0:
            return []
        end = self._off + n * elem_size
        if end > self._len:
            raise WireError("truncated wire payload")
        out = list(struct.unpack_from(f"<{n}{fmt}", self._mv, self._off))
        self._off = end
        return out

    def string(self) -> str:
        n = self.count(1)
        raw = bytes(self.take(n))
        try:
            return raw.decode("utf-8")
        except UnicodeDecodeError as exc:
            raise WireError("invalid UTF-8 string") from exc

    def bytes_blob(self) -> bytes:
        n = self.count(1)
        return bytes(self.take(n))


class CancelToken:
    __slots__ = ("_id", "_finalizer", "__weakref__")

    def __init__(self) -> None:
        tid = int(_fn_token_new())
        self._id = tid
        self._finalizer = weakref.finalize(self, _fn_token_close, tid)

    @property
    def raw_id(self) -> int:
        return self._id

    def cancel(self) -> None:
        tid = self._id
        if tid != 0:
            _fn_token_cancel(tid)

    def close(self) -> None:
        tid = self._id
        self._id = 0
        if self._finalizer is not None:
            self._finalizer.detach()
            self._finalizer = None
        if tid != 0:
            _fn_token_close(tid)

    def __enter__(self) -> CancelToken:
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.close()


def cancel_token_id(token: CancelToken | None) -> int:
    if token is None:
        return 0
    if isinstance(token, CancelToken):
        return token.raw_id
    raise TypeError("token must be a CancelToken or None")


def _close_stream_quiet(sid: int) -> None:
    if sid != 0:
        _fn_stream_close(sid)


class Stream(Generic[T]):
    __slots__ = ("_id", "_dec", "_finalizer", "__weakref__")

    def __init__(self, stream_id: int, dec: Callable[[WireReader], T]) -> None:
        self._id = stream_id
        self._dec = dec
        self._finalizer = weakref.finalize(self, _close_stream_quiet, stream_id) if stream_id != 0 else None

    def close(self) -> None:
        sid = self._id
        self._id = 0
        if self._finalizer is not None:
            self._finalizer.detach()
            self._finalizer = None
        if sid != 0:
            _fn_stream_close(sid)

    def __enter__(self) -> Stream[T]:
        return self

    def __exit__(self, exc_type: Any, exc: Any, tb: Any) -> None:
        self.close()

    def __iter__(self) -> Iterator[T]:
        return self

    def _pull_one(self) -> tuple[bool, T | None]:
        sid = self._id
        if sid == 0:
            return False, None
        _, scratch_addr = _scratch()
        out_ptr = ctypes.c_void_p()
        out_len = ctypes.c_size_t()
        present = ctypes.c_uint8(0)
        st = _fn_stream_next(
            sid,
            scratch_addr,
            _SCRATCH_CAP,
            ctypes.byref(out_ptr),
            ctypes.byref(out_len),
            ctypes.byref(present),
        )
        raw = _take_out_bytes(out_ptr, out_len, scratch_addr)
        if st != 0:
            self._id = 0
            if self._finalizer is not None:
                self._finalizer.detach()
                self._finalizer = None
            raise error_from_code(st, raw.decode("utf-8", "replace"))
        if present.value == 0:
            self._id = 0
            if self._finalizer is not None:
                self._finalizer.detach()
                self._finalizer = None
            return False, None
        r = WireReader(raw)
        item = self._dec(r)
        r.ensure_end()
        return True, item

    def __next__(self) -> T:
        has_item, item = self._pull_one()
        if not has_item:
            raise StopIteration
        return item  # type: ignore[return-value]

    def __aiter__(self) -> Stream[T]:
        return self

    async def __anext__(self) -> T:
        try:
            has_item, item = await asyncio.to_thread(self._pull_one)
        except asyncio.CancelledError:
            self.close()
            raise
        if not has_item:
            raise StopAsyncIteration
        return item  # type: ignore[return-value]
`
	out := strings.ReplaceAll(tmpl, "__CPREFIX__", g.p)
	out = strings.ReplaceAll(out, "__LIB__", g.s.Library)
	out = strings.ReplaceAll(out, "__ENV_VAR__", envVar)
	out = strings.ReplaceAll(out, "__FAST_SETUP__", strings.TrimSuffix(g.fastSetup.String(), "\n"))
	return out
}

func (g *pyGen) renderInitPy() string {
	var b strings.Builder
	b.WriteString("# Code generated by logos bind. DO NOT EDIT.\nfrom __future__ import annotations\n\n")
	b.WriteString("import asyncio\nfrom collections.abc import Mapping, Sequence\nimport ctypes\nfrom dataclasses import dataclass\nfrom typing import Any, TypeAlias\nimport weakref\n\nfrom . import _ffi\n")

	for _, name := range []string{"LogosError", "GoError", "GoPanicError", "InvalidHandleError", "WireError", "CancelToken", "Stream"} {
		if !g.usedTypes[name] {
			fmt.Fprintf(&b, "%s = _ffi.%s\n", name, name)
		}
	}
	b.WriteString("\n")
	if g.typeDefs.Len() > 0 {
		b.WriteString(g.typeDefs.String())
	}
	if g.codecDefs.Len() > 0 {
		b.WriteString(g.codecDefs.String())
		b.WriteByte('\n')
	}
	b.WriteString(g.apiDefs.String())
	b.WriteString("\n__all__ = [\n")
	for _, exp := range g.exports {
		fmt.Fprintf(&b, "    %q,\n", exp)
	}
	b.WriteString("]\n")
	return b.String()
}

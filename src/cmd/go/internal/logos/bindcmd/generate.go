// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/format"
	"go/types"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type bindings struct {
	bridge []byte
	shim   []byte
	kotlin []byte
}

type generator struct {
	pkg      *types.Package
	imports  map[string]string
	ids      map[string]int
	structs  map[string]*types.Named
	goCode   strings.Builder
	cases    strings.Builder
	ktTypes  strings.Builder
	ktAPI    strings.Builder
	ktCode   strings.Builder
	ops      int
	suspends bool
	flows    bool
}

type function struct {
	name        string
	decode      []string
	args        []string
	ktParams    []string
	ktEncode    []string
	result      types.Type
	withContext bool
	withError   bool
}

type sequence struct {
	elem      types.Type
	variables string
	check     string
}

type codecBody struct {
	enc, dec, ktEnc, ktDec string
}

type basicKind struct {
	kotlin string
	size   int
	read   string
	write  string
}

var basicKinds = map[types.BasicKind]basicKind{
	types.Bool:    {"Boolean", 1, "r.u8() != 0L", "w.put(if (v) 1L else 0L, 1)"},
	types.Int8:    {"Byte", 1, "r.u8().toByte()", "w.put(v.toLong(), 1)"},
	types.Int16:   {"Short", 2, "r.get(2).toShort()", "w.put(v.toLong(), 2)"},
	types.Int32:   {"Int", 4, "r.get(4).toInt()", "w.put(v.toLong(), 4)"},
	types.Int64:   {"Long", 8, "r.get(8)", "w.put(v, 8)"},
	types.Int:     {"Long", 8, "r.get(8)", "w.put(v, 8)"},
	types.Uint8:   {"UByte", 1, "r.u8().toUByte()", "w.put(v.toLong(), 1)"},
	types.Uint16:  {"UShort", 2, "r.get(2).toUShort()", "w.put(v.toLong(), 2)"},
	types.Uint32:  {"UInt", 4, "r.get(4).toUInt()", "w.put(v.toLong(), 4)"},
	types.Uint64:  {"ULong", 8, "r.get(8).toULong()", "w.put(v.toLong(), 8)"},
	types.Uint:    {"ULong", 8, "r.get(8).toULong()", "w.put(v.toLong(), 8)"},
	types.Float32: {"Float", 4, "Float.fromBits(r.get(4).toInt())", "w.put(v.toRawBits().toLong(), 4)"},
	types.Float64: {"Double", 8, "Double.fromBits(r.get(8))", "w.put(v.toRawBits(), 8)"},
}

func generate(pkg *types.Package, javaPackage, library string) (*bindings, error) {
	g := &generator{
		pkg:     pkg,
		imports: map[string]string{pkg.Path(): "target"},
		ids:     map[string]int{},
		structs: map[string]*types.Named{},
	}
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		fn, ok := scope.Lookup(name).(*types.Func)
		if !ok || !fn.Exported() {
			continue
		}
		if err := g.bind(fn); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if g.ops == 0 {
		return nil, fmt.Errorf("package %s exports no functions", pkg.Path())
	}
	bridge, err := g.bridge()
	if err != nil {
		return nil, err
	}
	mangled := strings.ReplaceAll(strings.ReplaceAll(javaPackage, "_", "_1"), ".", "_")
	return &bindings{
		bridge: bridge,
		shim:   fmt.Appendf(nil, shimSource, mangled),
		kotlin: g.kotlin(javaPackage, library),
	}, nil
}

func (g *generator) bind(fn *types.Func) error {
	f, err := g.signature(fn)
	if err != nil {
		return err
	}
	seq, err := sequenceOf(f.result)
	if err != nil {
		return err
	}
	fmt.Fprintf(&g.cases, "case %d:\n%s\nr.end()\n", g.ops, strings.Join(f.decode, "\n"))
	if seq != nil {
		err = g.sequenceFunction(f, seq)
	} else {
		err = g.valueFunction(f)
	}
	g.ops++
	return err
}

func (g *generator) signature(fn *types.Func) (*function, error) {
	sig := fn.Signature()
	if sig.TypeParams().Len() != 0 || sig.Variadic() {
		return nil, fmt.Errorf("generic and variadic functions cannot be bound")
	}
	f := &function{name: fn.Name()}
	params := slices.Collect(sig.Params().Variables())
	if len(params) > 0 && isNamed(params[0].Type(), "context", "Context") {
		f.withContext = true
		f.args = []string{"ctx"}
		params = params[1:]
	}
	for i, p := range params {
		id, kt, err := g.codec(p.Type())
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", i, err)
		}
		name := p.Name()
		if name == "" || name == "_" {
			name = fmt.Sprintf("a%d", i)
		}
		f.decode = append(f.decode, fmt.Sprintf("a%d := logosDec%d(r)", i, id))
		f.args = append(f.args, fmt.Sprintf("a%d", i))
		f.ktParams = append(f.ktParams, "`"+name+"`: "+kt)
		f.ktEncode = append(f.ktEncode, fmt.Sprintf("enc%d(logosW, `%s`)", id, name))
	}
	results := slices.Collect(sig.Results().Variables())
	if n := len(results); n > 0 && isError(results[n-1].Type()) {
		f.withError = true
		results = results[:n-1]
	}
	if len(results) > 1 {
		return nil, fmt.Errorf("at most one result besides a final error can be bound")
	}
	for _, r := range results {
		f.result = r.Type()
	}
	return f, nil
}

func (f *function) call() string {
	return "target." + f.name + "(" + strings.Join(f.args, ", ") + ")"
}

func (f *function) ktInput() string {
	return "val logosW = LogosWriter(); " + strings.Join(f.ktEncode, "; ")
}

func (g *generator) sequenceFunction(f *function, seq *sequence) error {
	if f.withError {
		return fmt.Errorf("a function returning a sequence cannot also return an error")
	}
	id, kt, err := g.codec(seq.elem)
	if err != nil {
		return fmt.Errorf("sequence element: %w", err)
	}
	ctx := "_"
	if f.withContext {
		ctx = "ctx"
	}
	fmt.Fprintf(&g.cases, "%s, cancel := context.WithCancel(context.Background())\nreturn logosStart(cancel, func(emit func([]byte) bool) {\nseq := %s\nfor %s := range seq {\n%sw := &logosWriter{b: []byte{0}}\nlogosEnc%d(w, v)\nif !emit(w.b) {\nreturn\n}\n}\n})\n",
		ctx, f.call(), seq.variables, seq.check, id)
	fmt.Fprintf(&g.ktAPI, "    fun `%s`(%s): Flow<%s> = logosStream({ %s; call(%d, 0L, logosW.bytes()).get(8) }) { dec%d(it) }\n",
		lowerFirst(f.name), strings.Join(f.ktParams, ", "), kt, f.ktInput(), g.ops, id)
	g.flows = true
	return nil
}

func (g *generator) valueFunction(f *function) error {
	var lhs []string
	var reply strings.Builder
	kt, ktResult := "Unit", ".end()"
	invoke := fmt.Sprintf("call(%d, 0L, logosW.bytes())", g.ops)
	modifier := ""
	if f.withContext {
		g.cases.WriteString("ctx := logosContext(token)\n")
		g.suspends = true
		modifier, invoke = "suspend ", fmt.Sprintf("logosCancellable(%d, logosW.bytes())", g.ops)
	}
	body := invoke + ktResult
	if f.result != nil {
		id, spelled, err := g.codec(f.result)
		if err != nil {
			return fmt.Errorf("result: %w", err)
		}
		kt = spelled
		lhs = append(lhs, "v")
		fmt.Fprintf(&reply, "logosEnc%d(w, v)\n", id)
		body = fmt.Sprintf("val logosR = %s; val logosV = dec%d(logosR); logosR.end(); return logosV", invoke, id)
	}
	check := ""
	if f.withError {
		lhs = append(lhs, "err")
		check = "if err != nil {\nreturn logosFail(err.Error())\n}\n"
	}
	assign := ""
	if len(lhs) > 0 {
		assign = strings.Join(lhs, ", ") + " := "
	}
	fmt.Fprintf(&g.cases, "%s%s\n%sw := &logosWriter{b: []byte{0}}\n%sreturn w.b\n", assign, f.call(), check, reply.String())
	fmt.Fprintf(&g.ktAPI, "    %sfun `%s`(%s): %s { %s; %s }\n", modifier, lowerFirst(f.name), strings.Join(f.ktParams, ", "), kt, f.ktInput(), body)
	return nil
}

func (g *generator) bridge() ([]byte, error) {
	var src strings.Builder
	src.WriteString("// Code generated by logos bind. DO NOT EDIT.\n\npackage main\n\n/*\n#include <stdlib.h>\n*/\nimport \"C\"\n\nimport (\n\"context\"\n\"encoding/binary\"\n\"fmt\"\n\"sync\"\n\"unsafe\"\n")
	for _, path := range slices.Sorted(maps.Keys(g.imports)) {
		fmt.Fprintf(&src, "%s %q\n", g.imports[path], path)
	}
	src.WriteString(")\n")
	src.WriteString(bridgeRuntime)
	src.WriteString(g.goCode.String())
	fmt.Fprintf(&src, "\nfunc logosDispatch(op int, token int64, r *logosReader) []byte {\nswitch op {\n%s}\nreturn logosFail(\"unknown operation\")\n}\n", g.cases.String())
	bridge, err := format.Source([]byte(src.String()))
	if err != nil {
		return nil, fmt.Errorf("generated bridge does not parse: %w", err)
	}
	return bridge, nil
}

func (g *generator) kotlin(javaPackage, library string) []byte {
	var kt strings.Builder
	fmt.Fprintf(&kt, "// Code generated by logos bind. DO NOT EDIT.\n\npackage %s\n\n", javaPackage)
	if g.suspends || g.flows {
		kt.WriteString("import kotlinx.coroutines.suspendCancellableCoroutine\n")
	}
	if g.flows {
		kt.WriteString("import kotlinx.coroutines.flow.Flow\nimport kotlinx.coroutines.flow.flow\n")
	}
	fmt.Fprintf(&kt, "\nclass LogosGoException(message: String) : Exception(message)\n\n%s\ninternal object LogosNative {\n    init { System.loadLibrary(%q) }\n    external fun call(op: Int, token: Long, input: ByteArray): ByteArray\n}\n", g.ktTypes.String(), library)
	kt.WriteString(kotlinRuntime)
	fmt.Fprintf(&kt, "\nobject %s {\n%s%s", g.apiObjectName(), g.ktAPI.String(), g.ktCode.String())
	if g.suspends || g.flows {
		kt.WriteString(kotlinSuspendRuntime)
	}
	if g.flows {
		kt.WriteString(kotlinFlowRuntime)
	}
	kt.WriteString("}\n")
	return []byte(kt.String())
}

func (g *generator) apiObjectName() string {
	name := upperFirst(g.pkg.Name())
	for {
		conflict := kotlinRuntimeTypeNames[name]
		for dataClass := range g.structs {
			if dataClass == name {
				conflict = true
				break
			}
		}
		if !conflict {
			return name
		}
		name += "Bindings"
	}
}

var kotlinRuntimeTypeNames = map[string]bool{
	"LogosWriter":      true,
	"LogosReader":      true,
	"LogosNative":      true,
	"LogosGoException": true,
}

func (g *generator) codec(t types.Type) (int, string, error) {
	t = types.Unalias(t)
	kt, err := g.kotlinType(t)
	if err != nil {
		return 0, "", err
	}
	key := types.TypeString(t, nil)
	if id, ok := g.ids[key]; ok {
		return id, kt, nil
	}
	id := len(g.ids)
	g.ids[key] = id
	goType := types.TypeString(t, g.qualifier)
	body, err := g.body(t, goType)
	if err != nil {
		return 0, "", err
	}
	fmt.Fprintf(&g.goCode, "\nfunc logosEnc%d(w *logosWriter, v %s) {\n%s\n}\n\nfunc logosDec%d(r *logosReader) %s {\n%s\n}\n", id, goType, body.enc, id, goType, body.dec)
	fmt.Fprintf(&g.ktCode, "    private fun enc%d(w: LogosWriter, v: %s) { %s }\n    private fun dec%d(r: LogosReader): %s = %s\n", id, kt, body.ktEnc, id, kt, body.ktDec)
	return id, kt, nil
}

func (g *generator) body(t types.Type, goType string) (codecBody, error) {
	if elem, ok := optionElem(t); ok {
		return g.optionBody(elem, goType)
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return g.basicBody(u, goType), nil
	case *types.Slice:
		if isByte(u.Elem()) {
			return bytesBody(goType), nil
		}
		return g.sliceBody(u, goType)
	case *types.Map:
		return g.mapBody(u, goType)
	case *types.Struct:
		return g.structBody(t, u, goType)
	}
	return codecBody{}, fmt.Errorf("type %s cannot be bound", t)
}

func (g *generator) optionBody(elem types.Type, goType string) (codecBody, error) {
	e, _, err := g.codec(elem)
	return codecBody{
		enc:   fmt.Sprintf("if !v.Present {\nw.put(0, 1)\nreturn\n}\nw.put(1, 1)\nlogosEnc%d(w, v.Value)", e),
		dec:   fmt.Sprintf("var v %s\nif r.get(1) != 0 {\nv.Present = true\nv.Value = logosDec%d(r)\n}\nreturn v", goType, e),
		ktEnc: fmt.Sprintf("if (v == null) w.put(0L, 1) else { w.put(1L, 1); enc%d(w, v) }", e),
		ktDec: fmt.Sprintf("if (r.u8() == 0L) null else dec%d(r)", e),
	}, err
}

func (g *generator) basicBody(u *types.Basic, goType string) codecBody {
	if u.Kind() == types.String {
		return codecBody{
			enc:   "w.count(len(v))\nw.b = append(w.b, v...)",
			dec:   fmt.Sprintf("return %s(r.take(r.count()))", goType),
			ktEnc: "w.blob(v.encodeToByteArray())",
			ktDec: "r.blob().decodeToString()",
		}
	}
	k := basicKinds[u.Kind()]
	body := codecBody{
		enc:   fmt.Sprintf("w.put(uint64(v), %d)", k.size),
		dec:   fmt.Sprintf("return %s(r.get(%d))", goType, k.size),
		ktEnc: k.write,
		ktDec: k.read,
	}
	switch {
	case u.Kind() == types.Bool:
		body.enc = "if v {\nw.put(1, 1)\n} else {\nw.put(0, 1)\n}"
		body.dec = fmt.Sprintf("return %s(r.get(1) != 0)", goType)
	case u.Info()&types.IsFloat != 0:
		bits := k.size * 8
		g.imports["math"] = "math"
		body.enc = fmt.Sprintf("w.put(uint64(math.Float%dbits(float%d(v))), %d)", bits, bits, k.size)
		body.dec = fmt.Sprintf("return %s(math.Float%dfrombits(uint%d(r.get(%d))))", goType, bits, bits, k.size)
	}
	return body
}

func bytesBody(goType string) codecBody {
	return codecBody{
		enc:   "w.count(len(v))\nw.b = append(w.b, v...)",
		dec:   fmt.Sprintf("return %s(r.take(r.count()))", goType),
		ktEnc: "w.blob(v)",
		ktDec: "r.blob()",
	}
}

func (g *generator) sliceBody(u *types.Slice, goType string) (codecBody, error) {
	e, _, err := g.codec(u.Elem())
	return codecBody{
		enc:   fmt.Sprintf("w.count(len(v))\nfor _, x := range v {\nlogosEnc%d(w, x)\n}", e),
		dec:   fmt.Sprintf("n := r.count()\nv := make(%s, 0, min(n, len(r.b)))\nfor range n {\nv = append(v, logosDec%d(r))\n}\nreturn v", goType, e),
		ktEnc: fmt.Sprintf("w.put(v.size.toLong(), 4); for (x in v) enc%d(w, x)", e),
		ktDec: fmt.Sprintf("List(r.get(4).toInt()) { dec%d(r) }", e),
	}, err
}

func (g *generator) mapBody(u *types.Map, goType string) (codecBody, error) {
	k, _, err := g.codec(u.Key())
	if err != nil {
		return codecBody{}, err
	}
	e, _, err := g.codec(u.Elem())
	return codecBody{
		enc:   fmt.Sprintf("w.count(len(v))\nfor k, x := range v {\nlogosEnc%d(w, k)\nlogosEnc%d(w, x)\n}", k, e),
		dec:   fmt.Sprintf("n := r.count()\nv := make(%s, min(n, len(r.b)))\nfor range n {\nk := logosDec%d(r)\nv[k] = logosDec%d(r)\n}\nreturn v", goType, k, e),
		ktEnc: fmt.Sprintf("w.put(v.size.toLong(), 4); for ((k, x) in v) { enc%d(w, k); enc%d(w, x) }", k, e),
		ktDec: fmt.Sprintf("buildMap { repeat(r.get(4).toInt()) { val k = dec%d(r); put(k, dec%d(r)) } }", k, e),
	}, err
}

func (g *generator) structBody(t types.Type, u *types.Struct, goType string) (codecBody, error) {
	var encs, decs, ktEncs, ktDecs []string
	for f := range u.Fields() {
		e, _, err := g.codec(f.Type())
		if err != nil {
			return codecBody{}, err
		}
		encs = append(encs, fmt.Sprintf("logosEnc%d(w, v.%s)", e, f.Name()))
		decs = append(decs, fmt.Sprintf("v.%s = logosDec%d(r)", f.Name(), e))
		ktEncs = append(ktEncs, fmt.Sprintf("enc%d(w, v.`%s`)", e, lowerFirst(f.Name())))
		ktDecs = append(ktDecs, fmt.Sprintf("dec%d(r)", e))
	}
	name, err := g.kotlinType(t)
	return codecBody{
		enc:   strings.Join(encs, "\n"),
		dec:   fmt.Sprintf("var v %s\n%s\nreturn v", goType, strings.Join(decs, "\n")),
		ktEnc: strings.Join(ktEncs, "; "),
		ktDec: name + "(" + strings.Join(ktDecs, ", ") + ")",
	}, err
}

func (g *generator) kotlinType(t types.Type) (string, error) {
	t = types.Unalias(t)
	if elem, ok := optionElem(t); ok {
		return g.kotlinOption(elem)
	}
	named, isDeclared := t.(*types.Named)
	if isDeclared && !bindable(named) {
		return "", fmt.Errorf("type %s cannot be bound: it must be an exported, non-generic type", t)
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return kotlinBasic(u)
	case *types.Slice:
		if isByte(u.Elem()) {
			return "ByteArray", nil
		}
		s, err := g.kotlinType(u.Elem())
		return "List<" + s + ">", err
	case *types.Map:
		return g.kotlinMap(u)
	case *types.Struct:
		if isDeclared && u.NumFields() > 0 {
			return g.dataClass(named, u)
		}
	}
	return "", fmt.Errorf("type %s cannot be bound", t)
}

func bindable(named *types.Named) bool {
	obj := named.Obj()
	return obj.Exported() && obj.Pkg() != nil && named.TypeArgs().Len() == 0
}

func kotlinBasic(u *types.Basic) (string, error) {
	if u.Kind() == types.String {
		return "String", nil
	}
	if k, ok := basicKinds[u.Kind()]; ok {
		return k.kotlin, nil
	}
	return "", fmt.Errorf("type %s cannot be bound", u)
}

func (g *generator) kotlinOption(elem types.Type) (string, error) {
	if _, nested := optionElem(elem); nested {
		return "", fmt.Errorf("an option of the option %s cannot be bound", elem)
	}
	s, err := g.kotlinType(elem)
	return s + "?", err
}

func (g *generator) kotlinMap(u *types.Map) (string, error) {
	if _, ok := u.Key().Underlying().(*types.Basic); !ok {
		return "", fmt.Errorf("map key %s cannot be bound", u.Key())
	}
	k, err := g.kotlinType(u.Key())
	if err != nil {
		return "", err
	}
	v, err := g.kotlinType(u.Elem())
	return "Map<" + k + ", " + v + ">", err
}

func (g *generator) dataClass(named *types.Named, u *types.Struct) (string, error) {
	name := named.Obj().Name()
	if kotlinRuntimeTypeNames[name] {
		return "", fmt.Errorf("type %s cannot be bound: its Kotlin name is reserved by the generated runtime", name)
	}
	if prev, ok := g.structs[name]; ok {
		if !types.Identical(prev, named) {
			return "", fmt.Errorf("two bound types are named %s", name)
		}
		return name, nil
	}
	g.structs[name] = named
	var fields []string
	for f := range u.Fields() {
		if !f.Exported() || f.Embedded() {
			return "", fmt.Errorf("struct %s: field %s must be exported and not embedded", name, f.Name())
		}
		s, err := g.kotlinType(f.Type())
		if err != nil {
			return "", err
		}
		fields = append(fields, "val `"+lowerFirst(f.Name())+"`: "+s)
	}
	fmt.Fprintf(&g.ktTypes, "data class %s(%s)\n", name, strings.Join(fields, ", "))
	return name, nil
}

func (g *generator) qualifier(p *types.Package) string {
	if name, ok := g.imports[p.Path()]; ok {
		return name
	}
	name := fmt.Sprintf("p%d", len(g.imports))
	g.imports[p.Path()] = name
	return name
}

func isNamed(t types.Type, path, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == name && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path
}

func isByte(t types.Type) bool {
	b, ok := types.Unalias(t).(*types.Basic)
	return ok && b.Kind() == types.Uint8
}

func isError(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

func optionElem(t types.Type) (types.Type, bool) {
	if !isNamed(t, "logos/rt", "Option") {
		return nil, false
	}
	return types.Unalias(t).(*types.Named).TypeArgs().At(0), true
}

func sequenceOf(t types.Type) (*sequence, error) {
	switch {
	case t == nil:
		return nil, nil
	case isNamed(t, "iter", "Seq"):
		elem := types.Unalias(t).(*types.Named).TypeArgs().At(0)
		return &sequence{elem: elem, variables: "v"}, nil
	case isNamed(t, "iter", "Seq2"):
		args := types.Unalias(t).(*types.Named).TypeArgs()
		if !isError(args.At(1)) {
			return nil, fmt.Errorf("only iter.Seq2[V, error] can be bound, not %s", t)
		}
		check := "if err != nil {\nemit(logosFail(err.Error()))\nreturn\n}\n"
		return &sequence{elem: args.At(0), variables: "v, err", check: check}, nil
	}
	return nil, nil
}

func lowerFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

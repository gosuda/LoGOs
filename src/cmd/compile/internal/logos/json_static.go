// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"fmt"
	"slices"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"

	"internal/buildcfg"
)

const jsonAlias = "_logos_json"

const jsonImportPath = "logos/rt/json"

const jsontextAlias = "_logos_jsontext"
const jsontextImportPath = "encoding/json/jsontext"

const jsonRecv = "_logos_v"

type scalarKind int

const (
	scalarBool scalarKind = iota
	scalarInt
	scalarUint
	scalarFloat32
	scalarFloat64
	scalarString
)

type shapeKind int

const (
	shapeFallback shapeKind = iota
	shapeScalar
	shapePointer
	shapeSlice
	shapeUnion
)

type jsonShape struct {
	kind        shapeKind
	scalar      scalarKind
	nonNil      bool
	needsIsZero bool
}

type jsonField struct {
	goName    string
	key       string
	omitEmpty bool
	omitZero  bool
	quoted    bool
	shape     jsonShape
	pos       int
	required  int
	optSeen   int
	typ       types2.Type
	opt       types2.Type
}

type jsonStruct struct {
	name       string
	fields     []*jsonField
	defaults   []string
	required   []string
	optSeen    int
	staticJSON map[*types2.Named]bool
	holderPkg  *types2.Package
	pos        syntax.Pos
	qualify    func(*types2.Package) string
	cgoSource  bool
}

func (fl *fileLower) genQualifier(p *types2.Package) string {
	if p == fl.pkg.tpkg {
		return ""
	}
	return fl.synthQualifier(p)
}

func (fl *fileLower) lowerStaticJSON() {
	for _, decl := range fl.file.DeclList {
		if td, ok := decl.(*syntax.TypeDecl); ok {
			fl.lowerStaticJSONType(td)
		}
	}
}

func (fl *fileLower) lowerStaticJSONType(td *syntax.TypeDecl) {
	named := fl.declaredNamed(td)
	if named == nil {
		return
	}
	fields, jsonOK := types2.LogosStaticStruct(fl.pkg.info, named, td.Type)
	binaryFields, binaryOK := types2.LogosBinaryStruct(fl.pkg.info, named, td.Type)
	if !jsonOK && !binaryOK {
		return
	}
	if !jsonOK {
		fields = binaryFields
	}
	js := fl.buildJSONStruct(td.Name.Value, structUnderlying(named).(*types2.Struct), fields)
	js.pos = td.Pos()
	hasOptionUnsafeMarshal := false
	hasOptionUnsafeUnmarshal := false
	hasUnionUnsafe := false
	for _, f := range js.fields {
		if fieldHasUnsafeOptionForMarshal(f.typ, make(map[types2.Type]bool)) {
			hasOptionUnsafeMarshal = true
		}
		if fieldHasUnsafeOptionForUnmarshal(f.typ, make(map[types2.Type]bool)) {
			hasOptionUnsafeUnmarshal = true
		}
		if f.shape.kind == shapeUnion || hasUnionMembers(f.typ) {
			hasUnionUnsafe = true
		}
		if _, ok := unionContainerOf(f.typ); ok {
			hasUnionUnsafe = true
		}
	}
	var b strings.Builder
	if jsonOK && !userDeclaresMethod(named, "MarshalJSON") {
		plan := fl.planJSONWalk(js, named)
		vname := ""
		if plan.stateful {
			if key := fl.ensureJSONHelper(plan, named); key != "" {
				vname = fl.pkg.jsonHelpers[key].vname
			}
		}
		if vname != "" {
			gen, genAddr := fl.jsonDispatcher(plan)
			fl.emitJSONHelpers(td.Pos(), plan)
			js.marshalTextWalk(&b, vname, gen, genAddr)
		} else {
			js.marshalText(&b)
		}
		if buildcfg.Experiment.JSONv2 && !userDeclaresMethod(named, "MarshalJSONTo") {
			if hasOptionUnsafeMarshal {
				js.marshalToRefusalText(&b)
			} else {
				js.marshalToText(&b)
			}
		}
	}
	if jsonOK {
		if !userDeclaresMethod(named, "UnmarshalJSON") {
			js.unmarshalText(&b)
			if buildcfg.Experiment.JSONv2 && !userDeclaresMethod(named, "UnmarshalJSONFrom") {
				// A union member has no reflective representation either:
				// the shadow decoder would fill an interface with
				// map[string]any or reject a valid document, so union
				// structs refuse non-default options like option structs.
				if hasOptionUnsafeUnmarshal || hasUnionUnsafe {
					js.unmarshalFromRefusalText(&b)
				} else {
					js.unmarshalFromText(&b)
				}
			}
		}
		js.keyFuncs(&b)
		js.missingFunc(&b)
		if fl.pkg.jsonUnionKeys == nil {
			fl.pkg.jsonUnionKeys = make(map[string]bool)
		}
		js.unionMemberKeys(&b, fl.pkg.jsonUnionKeys)
	}
	if binaryOK {
		fl.lowerStaticBinary(td, named, js, &b)
	}
	if b.Len() == 0 {
		return
	}
	text := b.String()
	fl.addGeneratedDecls(td.Pos(), text)
	fl.needJSON = fl.needJSON || strings.Contains(text, jsonAlias+".")
	fl.needJSONText = fl.needJSONText || strings.Contains(text, jsontextAlias+".")
	fl.needRT = fl.needRT || strings.Contains(text, rtAlias+".")
	fl.needBinary = fl.needBinary || strings.Contains(text, "_logos_b")
}

// fieldHasUnsafeOptionForMarshal reports whether reflection can expose an
// option value on the marshal path: through pointers, slices, arrays, maps,
// and named types. Every option but a bare pointer or a union lowers to the
// method-free rt.Option struct, which the reflective encoder would write as
// a plain struct, so such a field is unsafe. A named type that declares a
// valid MarshalJSON method is opaque to the method encoder, which calls the
// method instead of traversing its contents, so the search stops there.
// Such a value has no bare reflective representation otherwise (rt.Option
// has no JSON methods), so the struct holding the field takes the refusal
// path on marshal. Union members stop the search: the union rule
// governs them.
// isBarePointerOption reports whether elem, the payload of an option type,
// lowers to a bare pointer, the one payload form reflection handles
// natively with nil as none.
func isBarePointerOption(elem types2.Type) bool {
	_, ok := elem.(*types2.Pointer)
	return ok
}

// isUnionOption reports whether elem, the payload of an option type, is a
// closed union, which lowers to the bare interface with nil as none.
func isUnionOption(elem types2.Type) bool {
	_, ok := types2.LogosUnionMembers(elem)
	return ok
}

func fieldHasUnsafeOptionForMarshal(t types2.Type, seen map[types2.Type]bool) bool {
	t = unaliasConstView(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	if o, ok := t.(*types2.Option); ok {
		if !types2.LogosOptionIsBare(o.Elem) {
			return true
		}
		if elem := unaliasConstView(o.Elem); !isBarePointerOption(elem) && !isUnionOption(elem) {
			return true
		}
		return fieldHasUnsafeOptionForMarshal(o.Elem, seen)
	}
	if _, ok := types2.LogosUnionMembers(t); ok {
		return false
	}
	switch u := t.(type) {
	case *types2.Pointer:
		return fieldHasUnsafeOptionForMarshal(u.Elem(), seen)
	case *types2.Slice:
		return fieldHasUnsafeOptionForMarshal(u.Elem(), seen)
	case *types2.Array:
		return fieldHasUnsafeOptionForMarshal(u.Elem(), seen)
	case *types2.Map:
		return fieldHasUnsafeOptionForMarshal(u.Elem(), seen)
	case *types2.Named:
		if u.Obj() != nil {
			if obj, _, _ := types2.LookupFieldOrMethod(u, true, u.Obj().Pkg(), "MarshalJSON"); isMarshalJSONSignature(obj) {
				return false
			}
		}
		return fieldHasUnsafeOptionForMarshal(u.Underlying(), seen)
	}
	return false
}

// fieldHasUnsafeOptionForUnmarshal reports whether reflection can expose an
// option value on the unmarshal path. It walks the same shapes as the
// marshal variant, but the boundary is a valid UnmarshalJSON or
// UnmarshalJSONFrom method, which the reflective decoder calls instead of
// traversing. A struct holding a field that stays unsafe takes the refusal
// path on unmarshal; a struct that is only union-unsafe takes the
// reflective exempt path.
func fieldHasUnsafeOptionForUnmarshal(t types2.Type, seen map[types2.Type]bool) bool {
	t = unaliasConstView(t)
	if seen[t] {
		return false
	}
	seen[t] = true
	if o, ok := t.(*types2.Option); ok {
		if !types2.LogosOptionIsBare(o.Elem) {
			return true
		}
		if elem := unaliasConstView(o.Elem); !isBarePointerOption(elem) && !isUnionOption(elem) {
			return true
		}
		return fieldHasUnsafeOptionForUnmarshal(o.Elem, seen)
	}
	if _, ok := types2.LogosUnionMembers(t); ok {
		return false
	}
	switch u := t.(type) {
	case *types2.Pointer:
		return fieldHasUnsafeOptionForUnmarshal(u.Elem(), seen)
	case *types2.Slice:
		return fieldHasUnsafeOptionForUnmarshal(u.Elem(), seen)
	case *types2.Array:
		return fieldHasUnsafeOptionForUnmarshal(u.Elem(), seen)
	case *types2.Map:
		return fieldHasUnsafeOptionForUnmarshal(u.Elem(), seen)
	case *types2.Named:
		if hasUnmarshalJSON(u) || hasUnmarshalFrom(u) {
			return false
		}
		return fieldHasUnsafeOptionForUnmarshal(u.Underlying(), seen)
	}
	return false
}

func (fl *fileLower) declaredNamed(td *syntax.TypeDecl) *types2.Named {
	if td.Alias || len(td.TParamList) > 0 {
		return nil
	}
	tn, ok := fl.pkg.info.Defs[td.Name].(*types2.TypeName)
	if !ok {
		return nil
	}
	named, _ := tn.Type().(*types2.Named)
	return named
}

func userDeclaresMethod(named *types2.Named, name string) bool {
	for i := range named.NumMethods() {
		m := named.Method(i)
		if m.Name() == name && m.Pos().IsKnown() {
			return true
		}
	}
	return false
}

func (fl *fileLower) addGeneratedDecls(pos syntax.Pos, text string) {
	decls := parseGeneratedDecls(text, pos)
	for _, d := range decls {
		if vd, ok := d.(*syntax.VarDecl); ok && strings.Contains(text, rodataMarker+"\nvar "+vd.NameList[0].Value) {
			fl.rodataVars = append(fl.rodataVars, rodataVar{vd: vd})
		}
	}
	fl.constDecls = append(fl.constDecls, decls...)
	fl.constText += "\n" + text
}

func parseGeneratedDecls(text string, pos syntax.Pos) []syntax.Decl {
	decls := parseConstMapDecls(text, pos)
	for _, d := range decls {
		syntax.Inspect(d, func(n syntax.Node) bool {
			if cc, ok := n.(*syntax.CaseClause); ok {
				cc.Colon = pos
			}
			return true
		})
	}
	return decls
}

func (fl *fileLower) buildJSONStruct(name string, st *types2.Struct, fields []*types2.Var) *jsonStruct {
	js := &jsonStruct{name: name, staticJSON: fl.pkg.info.LogosStaticJSON, holderPkg: fl.pkg.tpkg, qualify: fl.genQualifier, cgoSource: fl.cgoSource}

	for _, fld := range fields {
		i := fieldIndexOf(st, fld)
		if i < 0 {
			continue
		}
		info, ok := types2.LogosJSONFieldOf(st, i)
		if !ok {
			continue
		}
		f := &jsonField{
			goName:    fld.Name(),
			key:       info.Name,
			omitEmpty: info.OmitEmpty,
			omitZero:  info.OmitZero,
			pos:       len(js.fields),
			required:  -1,
			optSeen:   -1,
			typ:       fld.Type(),
		}
		f.shape = fl.classifyJSONField(fld.Type())
		if o := fl.asOptionThroughConst(f.typ); o != nil {
			if !types2.LogosOptionIsBare(o.Elem) {
				f.opt = o.Elem
			}
			if !hasUnmarshalMethods(f.typ) {
				f.optSeen = js.optSeen
				js.optSeen++
			}
		}
		f.quoted = info.StringOpt && isQuotableForString(f.typ, f.shape)
		if f.shape.nonNil {
			f.required = len(js.required)
			js.required = append(js.required, f.goName)
		}
		js.fields = append(js.fields, f)
	}
	for _, d := range fl.pkg.info.LogosFieldDefaults[st] {
		factory := fl.pkg.defaultFactoryPlan()[d.Owner+"."+d.Field]
		js.defaults = append(js.defaults, fmt.Sprintf("%s.%s = %s()", jsonRecv, d.Field, factory))
	}
	return js
}

func fieldIndexOf(st *types2.Struct, fld *types2.Var) int {
	for i := range st.NumFields() {
		if st.Field(i) == fld {
			return i
		}
	}
	return -1
}
func (fl *fileLower) nonBareOptionElem(t types2.Type) types2.Type {
	if cv, ok := types2.Unalias(t).(*types2.ConstView); ok {
		t = cv.Elem
	}
	o := fl.asOption(t)
	if o == nil || types2.LogosOptionIsBare(o.Elem) {
		return nil
	}
	return o.Elem
}

func (fl *fileLower) classifyJSONField(t types2.Type) jsonShape {
	if cv, ok := types2.Unalias(t).(*types2.ConstView); ok {
		t = cv.Elem
	}
	_, bare := types2.Unalias(t).(*types2.Pointer)
	if o := fl.asOption(t); o != nil {
		t = o.Elem
		if _, ok := types2.Unalias(t).(*types2.Pointer); !ok {
			return jsonShape{kind: shapeFallback}
		}
	}
	shape := fl.classifyShape(t)
	shape.nonNil = bare
	return shape
}

func (fl *fileLower) classifyShape(t types2.Type) jsonShape {
	if _, ok := types2.LogosUnionMembers(t); ok {
		return jsonShape{kind: shapeUnion}
	}
	switch c := types2.Unalias(t).(type) {
	case *types2.Pointer:
		return fl.scalarShape(c.Elem(), shapePointer)
	case *types2.Slice:
		return fl.scalarShape(c.Elem(), shapeSlice)
	}
	return fl.scalarShape(t, shapeScalar)
}

func (fl *fileLower) scalarShape(elem types2.Type, k shapeKind) jsonShape {
	kind, ok := scalarOf(elem)
	if !ok || (k == shapeSlice && kind == scalarUint && isByteSized(elem)) {
		return jsonShape{kind: shapeFallback}
	}
	shape := jsonShape{kind: k, scalar: kind}
	if k == shapeScalar || k == shapePointer {
		shape.needsIsZero = needsIsZero(elem)
	}
	return shape
}

func isByteSized(t types2.Type) bool {
	b, ok := t.Underlying().(*types2.Basic)
	return ok && b.Kind() == types2.Uint8
}

var jsonMethodNames = append(slices.Clone(marshalMethodNames), unmarshalMethodNames...)

func scalarOf(t types2.Type) (scalarKind, bool) {
	switch c := types2.Unalias(t).(type) {
	case *types2.Basic:
		return basicScalar(c)
	case *types2.Named:
		b, ok := c.Underlying().(*types2.Basic)
		if !ok || hasJSONMethods(c) {
			return 0, false
		}
		return basicScalar(b)
	}
	return 0, false
}

func hasJSONMethods(named *types2.Named) bool {
	obj := named.Obj()
	if obj.Pkg() != nil && obj.Pkg().Path() == "encoding/json" {
		return true
	}
	return hasMethodNamed(named, jsonMethodNames)
}

var marshalMethodNames = []string{
	"MarshalJSON", "MarshalJSONTo", "MarshalText", "AppendText",
}

var unmarshalMethodNames = []string{
	"UnmarshalJSON", "UnmarshalJSONFrom", "UnmarshalText",
}

func unaliasConstView(t types2.Type) types2.Type {
	for {
		u := types2.Unalias(t)
		switch v := u.(type) {
		case *types2.ConstView:
			t = v.Elem
		case *types2.ReadonlyDescendants:
			t = v.Elem
		default:
			return u
		}
	}
}

func hasMethodNamed(t types2.Type, names []string) bool {
	u := unaliasConstView(t)
	if p, ok := u.(*types2.Pointer); ok {
		u = unaliasConstView(p.Elem())
	}
	named, ok := u.(*types2.Named)
	if !ok || named.Obj() == nil {
		return false
	}
	ptr := types2.NewPointer(named)
	for _, name := range names {
		if m, _, _ := types2.LookupFieldOrMethod(ptr, false, named.Obj().Pkg(), name); m != nil {
			return true
		}
	}
	return false
}

func hasMarshalMethods(t types2.Type) bool {
	if isExactNumber(t) {
		return true
	}
	return hasMethodNamed(t, marshalMethodNames)
}

func hasUnmarshalMethods(t types2.Type) bool {
	if isExactNumber(t) {
		return true
	}
	return hasMethodNamed(t, unmarshalMethodNames)
}

func jsonUnmarshalMethod(t types2.Type, name string) *types2.Func {
	u := unaliasConstView(t)
	if p, ok := u.(*types2.Pointer); ok {
		u = unaliasConstView(p.Elem())
	}
	named, ok := u.(*types2.Named)
	if !ok || named.Obj() == nil {
		return nil
	}
	ptr := types2.NewPointer(named)
	m, _, _ := types2.LookupFieldOrMethod(ptr, false, named.Obj().Pkg(), name)
	fn, ok := m.(*types2.Func)
	if !ok {
		return nil
	}
	return fn
}

// promotedDecoderInit initializes one embedded pointer field on the promotion
// path of a union member: sel is the dotted field selector from the scratch
// value and elem is the element type spelling for new(...).
type promotedDecoderInit struct {
	sel  string
	elem string
}

// jsonTrialDecoder reports whether the generated union trial can call
// UnmarshalJSON on a zero value of t, and if so the embedded pointer fields
// the trial must initialize. The method may be declared directly or promoted
// through embedded fields. The trial declares a zero scratch value, so a
// method reached through an embedded pointer would write through nil: the
// returned inits allocate each such field before dispatch, in path order. A
// path through an embedded interface, a generic instantiation, or a field the
// holder package cannot assign stays unsupported, and every other form stays
// untriable.
func jsonTrialDecoder(t types2.Type, holderPkg *types2.Package, qual func(*types2.Package) string) ([]promotedDecoderInit, bool) {
	u := unaliasConstView(t)
	if p, ok := u.(*types2.Pointer); ok {
		u = unaliasConstView(p.Elem())
	}
	var (
		st    *types2.Struct
		named *types2.Named
		pkg   *types2.Package
	)
	if n, ok := u.(*types2.Named); ok {
		if n.Obj() == nil {
			return nil, false
		}
		if unboundParams(n) {
			return nil, false
		}
		named = n
		pkg = n.Obj().Pkg()
		under := unaliasConstView(n.Underlying())
		if _, ok := under.(*types2.Interface); ok {
			return nil, false
		}
		s, ok := under.(*types2.Struct)
		if !ok {
			if !hasUnmarshalJSON(named) {
				return nil, false
			}
			return nil, true
		}
		st = s
	} else if s, ok := u.(*types2.Struct); ok {
		st = s
	} else {
		return nil, false
	}
	lookup := types2.Type(st)
	if named != nil {
		lookup = named
	}
	m, index, _ := types2.LookupFieldOrMethod(types2.NewPointer(lookup), false, pkg, "UnmarshalJSON")
	fn, ok := m.(*types2.Func)
	if !ok || !jsonUnmarshalSignature("UnmarshalJSON", fn) {
		return nil, false
	}
	inits, ok := promotedDecoderInits(st, index, holderPkg, qual)
	if !ok {
		return nil, false
	}
	return inits, true
}

func promotedDecoderInits(st *types2.Struct, index []int, holderPkg *types2.Package, qual func(*types2.Package) string) ([]promotedDecoderInit, bool) {
	var out []promotedDecoderInit
	var sel []string
	// Only an emitted init names a field, so only an init selector must be
	// assignable from the holder package. A value-only path names nothing;
	// unexported value fields on it are fine. Track the selector prefix:
	// once it leaves what the holder can assign, any deeper init fails.
	assignable := true
	// The last index entry names the method itself in its declaring type;
	// only the earlier entries are embedded field steps to walk.
	steps := index
	if len(steps) > 0 {
		steps = steps[:len(steps)-1]
	}
	for pos, i := range steps {
		last := pos == len(steps)-1
		if i < 0 || i >= st.NumFields() {
			return nil, false
		}
		f := st.Field(i)
		if !f.Exported() && (holderPkg == nil || f.Pkg() != holderPkg) {
			assignable = false
		}
		sel = append(sel, f.Name())
		ft := unaliasConstView(f.Type())
		var elem types2.Type
		elemSpell := ""
		isPtr := false
		if p, ok := types2.Unalias(ft).(*types2.Pointer); ok {
			isPtr = true
			elem = unaliasConstView(p.Elem())
			// Spell the allocation through the field's own pointer
			// element, which keeps an accessible alias: for an
			// embedded *Exported where Exported is an alias for an
			// unexported type, the holder writes new(g.Exported),
			// not new(g.hidden), which names an unreachable type.
			elemSpell = types2.TypeString(p.Elem(), qual)
			ft = elem
		}
		if unboundParams(ft) {
			return nil, false
		}
		for {
			named, ok := ft.(*types2.Named)
			if !ok {
				break
			}
			ft = unaliasConstView(named.Underlying())
		}
		switch c := ft.(type) {
		case *types2.Struct:
			if isPtr {
				if !assignable {
					return nil, false
				}
				out = append(out, promotedDecoderInit{sel: strings.Join(sel, "."), elem: elemSpell})
			}
			st = c
		case *types2.Pointer, *types2.Interface:
			return nil, false
		default:
			if isPtr {
				if !assignable {
					return nil, false
				}
				out = append(out, promotedDecoderInit{sel: strings.Join(sel, "."), elem: elemSpell})
			}
			if !last {
				return nil, false
			}
		}
	}
	return out, true
}

// unboundParams reports whether t's spelling can name an unbound type
// parameter: a generic declaration, an instantiation over one, or the
// parameter itself. A named generic instantiation retains its origin's
// parameter list, so only a declaration without type arguments is rejected
// for having parameters; an instantiation is judged by its arguments.
// Concrete instantiations spell fine with new(...).
func unboundParams(t types2.Type) bool {
	u := types2.Unalias(t)
	if p, ok := u.(*types2.Pointer); ok {
		return unboundParams(p.Elem())
	}
	if _, ok := u.(*types2.TypeParam); ok {
		return true
	}
	if named, ok := u.(*types2.Named); ok {
		if args := named.TypeArgs(); args != nil && args.Len() > 0 {
			for i := range args.Len() {
				if unboundParams(args.At(i)) {
					return true
				}
			}
			return false
		}
		return named.TypeParams() != nil && named.TypeParams().Len() > 0
	}
	return false
}

func jsonIsDecoderPointer(t types2.Type) bool {
	p, ok := types2.Unalias(t).(*types2.Pointer)
	if !ok {
		return false
	}
	named, ok := types2.Unalias(p.Elem()).(*types2.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	return named.Obj().Name() == "Decoder" && named.Obj().Pkg().Path() == "encoding/json/jsontext"
}

func jsonUnmarshalSignature(name string, fn *types2.Func) bool {
	sig, ok := fn.Type().(*types2.Signature)
	if !ok || sig.Variadic() {
		return false
	}
	switch name {
	case "UnmarshalJSON":
		return tupleMatches(sig.Params(), jsonIsByteSliceType) && tupleMatches(sig.Results(), jsonIsErrorType)
	case "UnmarshalText":
		return tupleMatches(sig.Params(), jsonIsByteSliceType) && tupleMatches(sig.Results(), jsonIsErrorType)
	case "UnmarshalJSONFrom":
		return tupleMatches(sig.Params(), jsonIsDecoderPointer) && tupleMatches(sig.Results(), jsonIsErrorType)
	}
	return false
}

func hasUnmarshalJSON(t types2.Type) bool {
	fn := jsonUnmarshalMethod(t, "UnmarshalJSON")
	return fn != nil && jsonUnmarshalSignature("UnmarshalJSON", fn)
}

func hasUnmarshalText(t types2.Type) bool {
	fn := jsonUnmarshalMethod(t, "UnmarshalText")
	return fn != nil && jsonUnmarshalSignature("UnmarshalText", fn)
}

func hasUnmarshalFrom(t types2.Type) bool {
	fn := jsonUnmarshalMethod(t, "UnmarshalJSONFrom")
	return fn != nil && jsonUnmarshalSignature("UnmarshalJSONFrom", fn)
}

func isExactNumber(t types2.Type) bool {
	u := unaliasConstView(t)
	if p, ok := u.(*types2.Pointer); ok {
		u = unaliasConstView(p.Elem())
	}
	named, ok := u.(*types2.Named)
	if !ok || named.Obj() == nil || named.Obj().Name() != "Number" {
		return false
	}
	b, ok := named.Underlying().(*types2.Basic)
	if !ok || b.Kind() != types2.String {
		return false
	}
	pkg := named.Obj().Pkg()
	return pkg != nil && pkg.Path() == "encoding/json"
}

func fallbackScalarKind(t types2.Type) (scalarKind, bool) {
	u := unaliasConstView(t)
	if p, ok := u.(*types2.Pointer); ok {
		u = unaliasConstView(p.Elem())
	}
	return scalarOfNamedOrBasic(u)
}

func scalarOfNamedOrBasic(t types2.Type) (scalarKind, bool) {
	if named, ok := t.(*types2.Named); ok && named.Obj() != nil && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == "encoding/json" && named.Obj().Name() == "Number" {
		return scalarString, true
	}
	switch c := t.(type) {
	case *types2.Basic:
		return basicScalar(c)
	case *types2.Named:
		b, ok := c.Underlying().(*types2.Basic)
		if !ok {
			return 0, false
		}
		return basicScalar(b)
	}
	return 0, false
}

func isQuotableForString(t types2.Type, shape jsonShape) bool {
	if shape.kind == shapeSlice || shape.kind == shapeUnion {
		return false
	}
	if shape.kind != shapeFallback {
		return true
	}
	if o := jsonOptionOf(unaliasConstView(t)); o != nil && !types2.LogosOptionIsBare(o.Elem) {
		elem := unaliasConstView(o.Elem)
		if _, ok := scalarOf(elem); ok {
			return true
		}
		// encoding/json.Number is not a scalar for the fast path: it
		// needs the quoted-number codec, but a `,string` option field
		// must still honor the tag exactly like the equivalent
		// *json.Number field.
		if isExactNumber(elem) {
			return true
		}
	}
	_, ok := fallbackScalarKind(t)
	return ok
}

func isIsZeroSignature(obj types2.Object) bool {
	fn, ok := obj.(*types2.Func)
	if !ok {
		return false
	}
	sig, ok := fn.Type().(*types2.Signature)
	if !ok {
		return false
	}
	if sig.Params().Len() != 0 || sig.Results().Len() != 1 {
		return false
	}
	b, ok := types2.Unalias(sig.Results().At(0).Type()).(*types2.Basic)
	return ok && b.Kind() == types2.Bool
}

func needsIsZero(t types2.Type) bool {
	u := unaliasConstView(t)
	if o, ok := u.(*types2.Option); ok {
		u = unaliasConstView(o.Elem)
	} else if n, ok := u.(*types2.Named); ok {
		if o, ok := n.Underlying().(*types2.Option); ok {
			u = types2.Unalias(o.Elem)
		}
	}
	if p, ok := u.(*types2.Pointer); ok {
		u = unaliasConstView(p.Elem())
	}
	named, ok := u.(*types2.Named)
	if !ok || named.Obj() == nil {
		return false
	}
	ptr := types2.NewPointer(named)
	obj, _, _ := types2.LookupFieldOrMethod(ptr, false, named.Obj().Pkg(), "IsZero")
	return obj != nil && isIsZeroSignature(obj)
}

func basicScalar(b *types2.Basic) (scalarKind, bool) {
	switch b.Kind() {
	case types2.Bool:
		return scalarBool, true
	case types2.Int, types2.Int8, types2.Int16, types2.Int32, types2.Int64:
		return scalarInt, true
	case types2.Uint, types2.Uint8, types2.Uint16, types2.Uint32, types2.Uint64, types2.Uintptr:
		return scalarUint, true
	case types2.Float32:
		return scalarFloat32, true
	case types2.Float64:
		return scalarFloat64, true
	case types2.String:
		return scalarString, true
	}
	return 0, false
}

func jsonImport(pos syntax.Pos) *syntax.ImportDecl {
	return at(&syntax.ImportDecl{
		LocalPkgName: nameOf(pos, jsonAlias),
		Path:         litOf(pos, fmt.Sprintf("%q", jsonImportPath), syntax.StringLit),
	}, pos)
}

const reflectAlias = "_logos_reflect"

func jsontextImport(pos syntax.Pos) *syntax.ImportDecl {
	return at(&syntax.ImportDecl{
		LocalPkgName: nameOf(pos, jsontextAlias),
		Path:         litOf(pos, fmt.Sprintf("%q", jsontextImportPath), syntax.StringLit),
	}, pos)
}

func reflectImport(pos syntax.Pos) *syntax.ImportDecl {
	return at(&syntax.ImportDecl{
		LocalPkgName: nameOf(pos, reflectAlias),
		Path:         litOf(pos, `"reflect"`, syntax.StringLit),
	}, pos)
}

func (fl *fileLower) helperEligibleType(t types2.Type) *types2.Named {
	u := types2.Unalias(t)
	if o, isOpt := u.(*types2.Option); isOpt {
		u = o.Elem
	}
	if p, ok := u.(*types2.Pointer); ok {
		u = types2.Unalias(p.Elem())
	}
	named, ok := u.(*types2.Named)
	if !ok || named.TypeArgs().Len() != 0 {
		return nil
	}
	if _, ok := structUnderlying(named).(*types2.Struct); !ok {
		return nil
	}
	if named.Obj().Pkg() != fl.pkg.tpkg {
		return nil
	}
	for i := range named.NumMethods() {
		m := named.Method(i)
		if m.Name() != "MarshalJSON" {
			continue
		}
		recv := m.Signature().Recv().Type()
		if p, ok := recv.(*types2.Pointer); ok {
			recv = p.Elem()
		}
		if recv != named {
			continue
		}
		if m.Pos().IsKnown() {
			return nil
		}
		return named
	}
	return nil
}

func (fl *fileLower) jsonTypeName(named *types2.Named) (string, bool) {
	if named.Obj().Pkg() != fl.pkg.tpkg {
		return "", false
	}
	return named.Obj().Name(), true
}

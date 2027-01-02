// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package bindcmd

import (
	"fmt"
	"go/types"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type TypeKind int

const (
	KindBool TypeKind = iota
	KindInt8
	KindInt16
	KindInt32
	KindInt64
	KindInt
	KindUint8
	KindUint16
	KindUint32
	KindUint64
	KindUint
	KindFloat32
	KindFloat64
	KindString
	KindBytes
	KindSlice
	KindMap
	KindOption
	KindStruct
	KindUnion
	KindHandle
)

type OptionRepr int

const (
	OptStruct OptionRepr = iota // logos/rt.Option[T]
	OptNil                      // bare Go pointer *T or bare Go union interface
)

type CloseMode int

const (
	CloseNone CloseMode = iota
	CloseVoid
	CloseError
)

type Schema struct {
	Pkg          *types.Package
	APIName      string
	Types        []*TypeRef
	Structs      []*StructDef
	Unions       []*UnionDef
	Handles      []*HandleDef
	Funcs        []*Op
	AllOps       []*Op
	HasAsync     bool
	HasStream    bool
	HasHandles   bool
	HasSensitive bool
}

type TypeRef struct {
	ID              int
	Key             string
	Kind            TypeKind
	OptRepr         OptionRepr
	GoType          types.Type
	KeyType         *TypeRef
	Elem            *TypeRef
	Struct          *StructDef
	Union           *UnionDef
	Handle          *HandleDef
	DirectSensitive bool
}

type StructDef struct {
	Name      string
	Named     *types.Named
	Fields    []FieldDef
	Sensitive bool
}

type FieldDef struct {
	GoName string
	Name   string
	Type   *TypeRef
}

type UnionDef struct {
	Name      string
	Named     *types.Named
	Variants  []VariantDef
	Sensitive bool
}

type VariantDef struct {
	PascalName string
	CamelName  string
	GoType     types.Type
	Type       *TypeRef
}

type HandleDef struct {
	ID        int
	Name      string
	Named     *types.Named
	CloseMode CloseMode
	Methods   []*Op
	Sensitive bool
}

type ParamDef struct {
	Name string
	Type *TypeRef
}

type StreamDef struct {
	Elem     *TypeRef
	Fallible bool
}

type Op struct {
	ID          int
	GoName      string
	Name        string
	Recv        *HandleDef
	Params      []ParamDef
	Result      *TypeRef
	Stream      *StreamDef
	WithContext bool
	WithError   bool
	Sensitive   bool
}

type factLoc struct {
	pkgPath string
	object  string
	path    string
}

func (l factLoc) child(step string) factLoc {
	if l.path == "" {
		return factLoc{pkgPath: l.pkgPath, object: l.object, path: step}
	}
	return factLoc{pkgPath: l.pkgPath, object: l.object, path: l.path + "." + step}
}

type schemaBuilder struct {
	loaded           *loadedPackage
	schema           *Schema
	typesByKey       map[string]*TypeRef
	structRefs       map[string]*TypeRef
	unionRefs        map[string]*TypeRef
	handleRefs       map[string]*TypeRef
	valueStructs     map[string]bool
	handleTypes      map[string]bool
	typeNames        map[string]types.Object
	resolvingOptions map[string]int
	typeBoundaries   int
}

var reservedTypeNames = map[string]bool{
	"LogosGoError":     true,
	"LogosGoException": true,
	"LogosRuntime":     true,
}

func buildSchema(loaded *loadedPackage) (*Schema, error) {
	b := &schemaBuilder{
		loaded:           loaded,
		schema:           &Schema{Pkg: loaded.pkg},
		typesByKey:       map[string]*TypeRef{},
		structRefs:       map[string]*TypeRef{},
		unionRefs:        map[string]*TypeRef{},
		handleRefs:       map[string]*TypeRef{},
		valueStructs:     map[string]bool{},
		handleTypes:      map[string]bool{},
		typeNames:        map[string]types.Object{},
		resolvingOptions: map[string]int{},
	}

	scope := loaded.pkg.Scope()
	for _, name := range scope.Names() {
		fn, ok := scope.Lookup(name).(*types.Func)
		if !ok || !fn.Exported() {
			continue
		}
		op, err := b.buildOp(fn, nil, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		b.schema.Funcs = append(b.schema.Funcs, op)
	}

	// Drain discovered handle types so methods returning new handle types
	// transitively bind their method sets as well.
	for i := 0; ; i++ {
		if i >= len(b.schema.Handles) {
			break
		}
		if err := b.populateHandleMethods(b.schema.Handles[i]); err != nil {
			return nil, err
		}
	}

	if len(b.schema.AllOps) == 0 {
		return nil, fmt.Errorf("package %s exports no bindable functions", loaded.pkg.Path())
	}

	for _, op := range b.schema.AllOps {
		if !op.Sensitive {
			for _, p := range op.Params {
				if p.Type.isSensitive() {
					op.Sensitive = true
					break
				}
			}
		}
		if !op.Sensitive && op.Result != nil && op.Result.isSensitive() {
			op.Sensitive = true
		}
		if !op.Sensitive && op.Stream != nil && op.Stream.Elem.isSensitive() {
			op.Sensitive = true
		}
		if op.Sensitive {
			b.schema.HasSensitive = true
		}
	}

	b.schema.APIName = b.pickAPIName()
	return b.schema, nil
}

func (b *schemaBuilder) isDeclSensitive(t types.Type) bool {
	if alias, ok := t.(*types.Alias); ok && alias.Obj().Pkg() != nil {
		if b.loaded.sensitive(alias.Obj().Pkg().Path()).hasType(alias.Obj().Name()) {
			return true
		}
	}
	u := types.Unalias(t)
	if named, ok := u.(*types.Named); ok && named.Obj().Pkg() != nil {
		if b.loaded.sensitive(named.Obj().Pkg().Path()).hasType(named.Obj().Name()) {
			return true
		}
	}
	if ptr, ok := u.(*types.Pointer); ok {
		if elem, ok := types.Unalias(ptr.Elem()).(*types.Named); ok && elem.Obj().Pkg() != nil {
			if b.loaded.sensitive(elem.Obj().Pkg().Path()).hasType(elem.Obj().Name()) {
				return true
			}
		}
	}
	return false
}

func (b *schemaBuilder) pickAPIName() string {
	name := upperFirst(sanitizeIdent(b.loaded.pkg.Name()))
	for {
		if !reservedTypeNames[name] && b.typeNames[name] == nil {
			return name
		}
		name += "Bindings"
	}
}

func (b *schemaBuilder) claimTypeName(named *types.Named) (string, error) {
	name := named.Obj().Name()
	if reservedTypeNames[name] {
		return "", fmt.Errorf("type %s cannot be bound: its name is reserved by the generated runtime", name)
	}
	if prev, ok := b.typeNames[name]; ok && prev != named.Obj() {
		return "", fmt.Errorf("two bound types are named %s", name)
	}
	b.typeNames[name] = named.Obj()
	return name, nil
}

func (b *schemaBuilder) buildOp(fn *types.Func, recv *HandleDef, factObject string) (*Op, error) {
	sig := fn.Signature()
	if sig.TypeParams().Len() != 0 || sig.Variadic() {
		return nil, fmt.Errorf("generic and variadic functions cannot be bound")
	}
	pkgPath := b.loaded.pkg.Path()
	if fn.Pkg() != nil {
		pkgPath = fn.Pkg().Path()
	}

	opKey := fn.Name()
	if recv != nil {
		opKey = recv.Name + "." + fn.Name()
	}
	op := &Op{
		ID:        len(b.schema.AllOps),
		GoName:    fn.Name(),
		Name:      lowerFirst(fn.Name()),
		Recv:      recv,
		Sensitive: b.loaded.sensitive(pkgPath).hasOp(opKey) || (recv != nil && recv.Sensitive),
	}

	rawParams := slices.Collect(sig.Params().Variables())
	paramOffset := 0
	if len(rawParams) > 0 && isNamed(rawParams[0].Type(), "context", "Context") {
		op.WithContext = true
		b.schema.HasAsync = true
		paramOffset = 1
	}

	usedParamNames := map[string]int{}
	for idx := paramOffset; idx < len(rawParams); idx++ {
		p := rawParams[idx]
		if b.isDeclSensitive(p.Type()) {
			op.Sensitive = true
		}
		loc := factLoc{pkgPath: pkgPath, object: factObject, path: "P" + strconv.Itoa(idx)}
		tr, err := b.resolveType(p.Type(), loc, false)
		if err != nil {
			return nil, fmt.Errorf("parameter %d: %w", idx-paramOffset, err)
		}
		name := p.Name()
		if name == "" || name == "_" {
			name = fmt.Sprintf("arg%d", idx-paramOffset)
		}
		if count := usedParamNames[name]; count > 0 {
			usedParamNames[name] = count + 1
			name = fmt.Sprintf("%s%d", name, count+1)
		} else {
			usedParamNames[name] = 1
		}
		op.Params = append(op.Params, ParamDef{Name: name, Type: tr})
	}

	rawResults := slices.Collect(sig.Results().Variables())
	if n := len(rawResults); n > 0 && isError(rawResults[n-1].Type()) {
		op.WithError = true
		rawResults = rawResults[:n-1]
	}
	if len(rawResults) > 1 {
		return nil, fmt.Errorf("at most one result besides a final error can be bound")
	}
	if len(rawResults) == 1 {
		resType := rawResults[0].Type()
		if b.isDeclSensitive(resType) {
			op.Sensitive = true
		}
		resLoc := factLoc{pkgPath: pkgPath, object: factObject, path: "R0"}
		stream, isSeq, err := b.resolveSequence(resType, resLoc)
		if err != nil {
			return nil, err
		}
		if isSeq {
			if op.WithError {
				return nil, fmt.Errorf("a function returning a sequence cannot also return an error")
			}
			op.Stream = stream
			b.schema.HasStream = true
		} else {
			tr, err := b.resolveType(resType, resLoc, false)
			if err != nil {
				return nil, fmt.Errorf("result: %w", err)
			}
			op.Result = tr
		}
	}

	b.schema.AllOps = append(b.schema.AllOps, op)
	return op, nil
}

func (b *schemaBuilder) resolveSequence(t types.Type, loc factLoc) (*StreamDef, bool, error) {
	u := types.Unalias(t)
	switch {
	case isNamed(u, "iter", "Seq"):
		elem := u.(*types.Named).TypeArgs().At(0)
		// iter.Seq[V] is func(yield func(V) bool), so V sits at P0.P0 in write_opt.
		tr, err := b.resolveType(elem, loc.child("P0.P0"), false)
		if err != nil {
			return nil, true, fmt.Errorf("sequence element: %w", err)
		}
		return &StreamDef{Elem: tr, Fallible: false}, true, nil
	case isNamed(u, "iter", "Seq2"):
		args := u.(*types.Named).TypeArgs()
		if !isError(args.At(1)) {
			return nil, true, fmt.Errorf("only iter.Seq2[V, error] can be bound, not %s", t)
		}
		tr, err := b.resolveType(args.At(0), loc.child("P0.P0"), false)
		if err != nil {
			return nil, true, fmt.Errorf("sequence element: %w", err)
		}
		return &StreamDef{Elem: tr, Fallible: true}, true, nil
	}
	return nil, false, nil
}

func (b *schemaBuilder) hasOpt(loc factLoc) bool {
	if loc.pkgPath == "" || loc.object == "" || loc.path == "" {
		return false
	}
	return b.loaded.facts(loc.pkgPath).hasOpt(loc.object, loc.path)
}

func (b *schemaBuilder) isLogosPkg(pkgPath string) bool {
	pf := b.loaded.facts(pkgPath)
	return pf != nil && pf.isLogos
}

func (b *schemaBuilder) internType(ref *TypeRef) *TypeRef {
	if existing, ok := b.typesByKey[ref.Key]; ok {
		return existing
	}
	ref.ID = len(b.schema.Types)
	b.typesByKey[ref.Key] = ref
	b.schema.Types = append(b.schema.Types, ref)
	return ref
}

func (b *schemaBuilder) wrapOption(repr OptionRepr, goType types.Type, inner *TypeRef) (*TypeRef, error) {
	if inner.Kind == KindOption {
		return nil, fmt.Errorf("nested option type %s cannot be bound", goType)
	}
	tag := "struct"
	if repr == OptNil {
		tag = "nil"
	}
	return b.internType(&TypeRef{
		Key:     "opt:" + tag + ":" + inner.Key + ":" + types.TypeString(goType, nil),
		Kind:    KindOption,
		OptRepr: repr,
		GoType:  goType,
		Elem:    inner,
	}), nil
}

func (b *schemaBuilder) enterOptionResolution(key string, t types.Type) (func(), error) {
	previous, active := b.resolvingOptions[key]
	if active && b.typeBoundaries == previous {
		return nil, fmt.Errorf("recursive option type %s cannot be bound", t)
	}
	b.resolvingOptions[key] = b.typeBoundaries
	return func() {
		if active {
			b.resolvingOptions[key] = previous
		} else {
			delete(b.resolvingOptions, key)
		}
	}, nil
}

func (b *schemaBuilder) resolveType(t types.Type, loc factLoc, inOption bool) (*TypeRef, error) {
	directSens := b.isDeclSensitive(t)
	sensTag := ""
	if directSens {
		sensTag = ":sens"
	}
	if alias, ok := t.(*types.Alias); ok && alias.Obj().Pkg() != nil {
		aliasPkg := alias.Obj().Pkg().Path()
		aliasName := alias.Obj().Name()
		if b.loaded.facts(aliasPkg).hasOpt(aliasName, "O") {
			if inOption {
				return nil, fmt.Errorf("nested option type %s cannot be bound", t)
			}
			optionKey := aliasPkg + "." + aliasName
			leaveOption, err := b.enterOptionResolution(optionKey, t)
			if err != nil {
				return nil, err
			}
			defer leaveOption()
			rhs := types.Unalias(t)
			if elem, isOptStruct := optionElem(rhs); isOptStruct {
				inner, err := b.resolveType(elem, factLoc{pkgPath: aliasPkg, object: aliasName, path: "O.E"}, true)
				if err != nil {
					return nil, err
				}
				ref, err := b.wrapOption(OptStruct, rhs, inner)
				if err != nil {
					return nil, err
				}
				if directSens {
					ref.DirectSensitive = true
				}
				return ref, nil
			}
			inner, err := b.resolveType(rhs, factLoc{pkgPath: aliasPkg, object: aliasName, path: "O.E"}, true)
			if err != nil {
				return nil, err
			}
			ref, err := b.wrapOption(OptNil, rhs, inner)
			if err != nil {
				return nil, err
			}
			if directSens {
				ref.DirectSensitive = true
			}
			return ref, nil
		}
	}
	t = types.Unalias(t)

	if elem, ok := optionElem(t); ok {
		if inOption {
			return nil, fmt.Errorf("nested option type %s cannot be bound", t)
		}
		inner, err := b.resolveType(elem, loc.child("E"), true)
		if err != nil {
			return nil, err
		}
		return b.wrapOption(OptStruct, t, inner)
	}

	if ptr, ok := t.(*types.Pointer); ok {
		return b.resolvePointer(ptr, loc, inOption)
	}

	named, isDeclared := t.(*types.Named)
	if isDeclared {
		if !bindableNamed(named) {
			return nil, fmt.Errorf("type %s cannot be bound: it must be an exported, non-generic type", t)
		}
		declPkg := named.Obj().Pkg().Path()
		declName := named.Obj().Name()
		if b.loaded.sensitive(declPkg).hasType(declName) {
			directSens = true
			sensTag = ":sens"
		}
		if b.loaded.facts(declPkg).hasOpt(declName, "O") {
			if inOption {
				return nil, fmt.Errorf("nested option type %s cannot be bound", t)
			}
			optionKey := typeID(named)
			leaveOption, err := b.enterOptionResolution(optionKey, t)
			if err != nil {
				return nil, err
			}
			defer leaveOption()
			if valueType := structOptionValue(named); valueType != nil {
				inner, err := b.resolveType(valueType, factLoc{pkgPath: declPkg, object: declName, path: "O.E"}, true)
				if err != nil {
					return nil, err
				}
				ref, err := b.wrapOption(OptStruct, named, inner)
				if err != nil {
					return nil, err
				}
				if directSens {
					ref.DirectSensitive = true
				}
				return ref, nil
			}
			inner, err := b.resolveType(named.Underlying(), factLoc{pkgPath: declPkg, object: declName, path: "O.E"}, true)
			if err != nil {
				return nil, err
			}
			ref, err := b.wrapOption(OptNil, named, inner)
			if err != nil {
				return nil, err
			}
			if directSens {
				ref.DirectSensitive = true
			}
			return ref, nil
		}
	}

	switch u := t.Underlying().(type) {
	case *types.Basic:
		kind, ok := basicTypeKinds[u.Kind()]
		if !ok {
			return nil, fmt.Errorf("type %s cannot be bound", t)
		}
		return b.internType(&TypeRef{
			Key:             "basic:" + types.TypeString(t, nil) + sensTag,
			Kind:            kind,
			GoType:          t,
			DirectSensitive: directSens,
		}), nil

	case *types.Slice:
		if isByte(u.Elem()) {
			return b.internType(&TypeRef{
				Key:             "bytes:" + types.TypeString(t, nil) + sensTag,
				Kind:            KindBytes,
				GoType:          t,
				DirectSensitive: directSens,
			}), nil
		}
		elem, err := b.resolveType(u.Elem(), loc.child("E"), false)
		if err != nil {
			return nil, err
		}
		return b.internType(&TypeRef{
			Key:             "slice:" + types.TypeString(t, nil) + ":" + elem.Key + sensTag,
			Kind:            KindSlice,
			GoType:          t,
			Elem:            elem,
			DirectSensitive: directSens,
		}), nil

	case *types.Map:
		if _, ok := u.Key().Underlying().(*types.Basic); !ok {
			return nil, fmt.Errorf("map key %s cannot be bound", u.Key())
		}
		keyRef, err := b.resolveType(u.Key(), loc.child("K"), false)
		if err != nil {
			return nil, err
		}
		elemRef, err := b.resolveType(u.Elem(), loc.child("E"), false)
		if err != nil {
			return nil, err
		}
		return b.internType(&TypeRef{
			Key:             "map:" + types.TypeString(t, nil) + ":" + keyRef.Key + ":" + elemRef.Key + sensTag,
			Kind:            KindMap,
			GoType:          t,
			KeyType:         keyRef,
			Elem:            elemRef,
			DirectSensitive: directSens,
		}), nil

	case *types.Struct:
		if !isDeclared {
			return nil, fmt.Errorf("anonymous struct %s cannot be bound", t)
		}
		return b.resolveValueStruct(named, u)

	case *types.Interface:
		if !isDeclared {
			return nil, fmt.Errorf("interface type %s cannot be bound", t)
		}
		if b.hasOpt(loc) {
			if inOption {
				return nil, fmt.Errorf("nested option type %s cannot be bound", t)
			}
			unionRef, err := b.resolveUnion(named)
			if err != nil {
				return nil, err
			}
			return b.wrapOption(OptNil, named, unionRef)
		}
		return b.resolveUnion(named)
	}

	return nil, fmt.Errorf("type %s cannot be bound", t)
}

func (b *schemaBuilder) resolvePointer(ptr *types.Pointer, loc factLoc, inOption bool) (*TypeRef, error) {
	elem, ok := types.Unalias(ptr.Elem()).(*types.Named)
	if !ok || !bindableNamed(elem) {
		return nil, fmt.Errorf("pointer type %s cannot be bound", ptr)
	}
	if _, isStruct := elem.Underlying().(*types.Struct); !isStruct {
		return nil, fmt.Errorf("pointer type %s cannot be bound", ptr)
	}
	id := typeID(elem)
	if b.valueStructs[id] {
		return nil, fmt.Errorf("type %s cannot be bound as both a value struct and a pointer handle", elem)
	}
	h, err := b.ensureHandle(elem)
	if err != nil {
		return nil, err
	}
	baseRef := b.internType(&TypeRef{
		Key:             "handle:" + id,
		Kind:            KindHandle,
		GoType:          ptr,
		Handle:          h,
		DirectSensitive: h.Sensitive,
	})

	if b.isLogosPkg(loc.pkgPath) {
		if b.hasOpt(loc) {
			if inOption {
				return nil, fmt.Errorf("nested option type %s cannot be bound", ptr)
			}
			return b.wrapOption(OptNil, ptr, baseRef)
		}
		return baseRef, nil
	}
	// Plain Go pointers have no static non-nil proof, so surface them as nullable
	// handles unless already inside an explicit logos/rt.Option[*T].
	if inOption {
		return baseRef, nil
	}
	return b.wrapOption(OptNil, ptr, baseRef)
}

func (b *schemaBuilder) ensureHandle(named *types.Named) (*HandleDef, error) {
	id := typeID(named)
	if ref, ok := b.handleRefs[id]; ok {
		return ref.Handle, nil
	}
	name, err := b.claimTypeName(named)
	if err != nil {
		return nil, err
	}
	b.handleTypes[id] = true
	b.schema.HasHandles = true
	sens := b.loaded.sensitive(named.Obj().Pkg().Path()).hasType(named.Obj().Name())
	h := &HandleDef{
		ID:        len(b.schema.Handles),
		Name:      name,
		Named:     named,
		Sensitive: sens,
	}
	ref := &TypeRef{
		Key:             "handle:" + id,
		Kind:            KindHandle,
		GoType:          types.NewPointer(named),
		Handle:          h,
		DirectSensitive: sens,
	}
	b.handleRefs[id] = b.internType(ref)
	b.schema.Handles = append(b.schema.Handles, h)
	return h, nil
}

func (b *schemaBuilder) populateHandleMethods(h *HandleDef) error {
	mset := types.NewMethodSet(types.NewPointer(h.Named))
	var funcs []*types.Func
	for i := range mset.Len() {
		sel := mset.At(i)
		// Skip methods promoted from embedded fields to keep receiver facts unambiguous.
		if len(sel.Index()) > 1 {
			continue
		}
		fn, ok := sel.Obj().(*types.Func)
		if ok && fn.Exported() {
			funcs = append(funcs, fn)
		}
	}
	slices.SortFunc(funcs, func(a, c *types.Func) int { return strings.Compare(a.Name(), c.Name()) })

	for _, fn := range funcs {
		sig := fn.Signature()
		if fn.Name() == "Close" && sig.TypeParams().Len() == 0 && !sig.Variadic() && sig.Params().Len() == 0 {
			switch sig.Results().Len() {
			case 0:
				h.CloseMode = CloseVoid
				continue
			case 1:
				if isError(sig.Results().At(0).Type()) {
					h.CloseMode = CloseError
					continue
				}
			}
			return fmt.Errorf("%s.Close: 0-argument Close must return nothing or error", h.Name)
		}
		factObj := methodFactObject(h.Named.Obj().Name(), sig.Recv(), fn.Name())
		op, err := b.buildOp(fn, h, factObj)
		if err != nil {
			return fmt.Errorf("%s.%s: %w", h.Name, fn.Name(), err)
		}
		h.Methods = append(h.Methods, op)
	}
	if h.CloseMode != CloseNone && types.SizesFor("gc", "amd64").Sizeof(h.Named) == 0 {
		return fmt.Errorf("zero-sized handle type %s with Close cannot be bound: zero-sized pointers do not provide stable ownership identity", h.Name)
	}
	return nil
}

func methodFactObject(typeName string, recv *types.Var, method string) string {
	if recv != nil {
		if _, isPtr := types.Unalias(recv.Type()).(*types.Pointer); isPtr {
			return "(*" + typeName + ")." + method
		}
	}
	return typeName + "." + method
}

func (b *schemaBuilder) resolveValueStruct(named *types.Named, st *types.Struct) (*TypeRef, error) {
	b.typeBoundaries++
	id := typeID(named)
	if b.handleTypes[id] {
		return nil, fmt.Errorf("type %s cannot be bound as both a value struct and a pointer handle", named)
	}
	if ref, ok := b.structRefs[id]; ok {
		return ref, nil
	}
	name, err := b.claimTypeName(named)
	if err != nil {
		return nil, err
	}
	b.valueStructs[id] = true
	declPkg := named.Obj().Pkg().Path()
	sens := b.loaded.sensitive(declPkg).hasType(named.Obj().Name())
	def := &StructDef{Name: name, Named: named, Sensitive: sens}
	ref := b.internType(&TypeRef{
		Key:             "struct:" + id,
		Kind:            KindStruct,
		GoType:          named,
		Struct:          def,
		DirectSensitive: sens,
	})
	b.structRefs[id] = ref

	for f := range st.Fields() {
		if !f.Exported() || f.Embedded() {
			return nil, fmt.Errorf("struct %s: field %s must be exported and not embedded", name, f.Name())
		}
		if b.isDeclSensitive(f.Type()) {
			def.Sensitive = true
			ref.DirectSensitive = true
		}
		floc := factLoc{pkgPath: declPkg, object: named.Obj().Name(), path: "F" + f.Name()}
		ftr, err := b.resolveType(f.Type(), floc, false)
		if err != nil {
			return nil, fmt.Errorf("struct %s.%s: %w", name, f.Name(), err)
		}
		def.Fields = append(def.Fields, FieldDef{
			GoName: f.Name(),
			Name:   lowerFirst(f.Name()),
			Type:   ftr,
		})
	}
	b.schema.Structs = append(b.schema.Structs, def)
	return ref, nil
}

func (b *schemaBuilder) resolveUnion(named *types.Named) (*TypeRef, error) {
	b.typeBoundaries++
	id := typeID(named)
	if ref, ok := b.unionRefs[id]; ok {
		return ref, nil
	}
	declPkg := named.Obj().Pkg().Path()
	declName := named.Obj().Name()
	pf := b.loaded.facts(declPkg)
	var members []string
	if pf != nil {
		members = pf.unions[declName]
	}
	if len(members) == 0 {
		if pf != nil && pf.bareUnions[declName] {
			return nil, fmt.Errorf("closed union %s cannot be bound: variants must be named types", named)
		}
		return nil, fmt.Errorf("interface type %s cannot be bound", named)
	}

	name, err := b.claimTypeName(named)
	if err != nil {
		return nil, err
	}
	sens := b.loaded.sensitive(declPkg).hasType(declName)
	def := &UnionDef{Name: name, Named: named, Sensitive: sens}
	ref := b.internType(&TypeRef{
		Key:             "union:" + id,
		Kind:            KindUnion,
		GoType:          named,
		Union:           def,
		DirectSensitive: sens,
	})
	b.unionRefs[id] = ref

	seenVariant := map[string]bool{}
	for _, rawMember := range members {
		mType, mPkgPath, mName, err := b.lookupUnionMember(rawMember)
		if err != nil {
			return nil, fmt.Errorf("union %s: %w", name, err)
		}
		if seenVariant[mName] {
			return nil, fmt.Errorf("union %s has duplicate variant name %s", name, mName)
		}
		seenVariant[mName] = true
		if b.isDeclSensitive(mType) {
			def.Sensitive = true
			ref.DirectSensitive = true
		}
		vRef, err := b.resolveType(mType, factLoc{pkgPath: mPkgPath}, false)
		if err != nil {
			return nil, fmt.Errorf("union %s variant %s: %w", name, mName, err)
		}
		def.Variants = append(def.Variants, VariantDef{
			PascalName: mName,
			CamelName:  lowerFirst(mName),
			GoType:     mType,
			Type:       vRef,
		})
	}
	b.schema.Unions = append(b.schema.Unions, def)
	return ref, nil
}

func (b *schemaBuilder) lookupUnionMember(spec string) (types.Type, string, string, error) {
	trimmed, isPtr := strings.CutPrefix(spec, "*")
	dot := strings.LastIndexByte(trimmed, '.')
	if dot <= 0 || dot == len(trimmed)-1 {
		return nil, "", "", fmt.Errorf("invalid union member %q", spec)
	}
	pkgPath := trimmed[:dot]
	typeName := trimmed[dot+1:]

	var targetPkg *types.Package
	if pkgPath == b.loaded.pkg.Path() {
		targetPkg = b.loaded.pkg
	} else {
		if b.loaded.importer == nil {
			return nil, "", "", fmt.Errorf("cannot import union member package %s", pkgPath)
		}
		var err error
		targetPkg, err = b.loaded.importer.Import(pkgPath)
		if err != nil {
			return nil, "", "", fmt.Errorf("importing %s: %w", pkgPath, err)
		}
	}
	tn, ok := targetPkg.Scope().Lookup(typeName).(*types.TypeName)
	if !ok || tn == nil {
		return nil, "", "", fmt.Errorf("package %s has no type %s", pkgPath, typeName)
	}
	t := tn.Type()
	if isPtr {
		t = types.NewPointer(t)
	}
	return t, pkgPath, typeName, nil
}

var basicTypeKinds = map[types.BasicKind]TypeKind{
	types.Bool:    KindBool,
	types.Int8:    KindInt8,
	types.Int16:   KindInt16,
	types.Int32:   KindInt32,
	types.Int64:   KindInt64,
	types.Int:     KindInt,
	types.Uint8:   KindUint8,
	types.Uint16:  KindUint16,
	types.Uint32:  KindUint32,
	types.Uint64:  KindUint64,
	types.Uint:    KindUint,
	types.Float32: KindFloat32,
	types.Float64: KindFloat64,
	types.String:  KindString,
}

func bindableNamed(named *types.Named) bool {
	obj := named.Obj()
	return obj != nil && obj.Exported() && obj.Pkg() != nil && named.TypeArgs().Len() == 0
}

func typeID(named *types.Named) string {
	return named.Obj().Pkg().Path() + "." + named.Obj().Name()
}

func isNamed(t types.Type, path, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Name() == name && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path
}

func isByte(t types.Type) bool {
	basic, ok := types.Unalias(t).(*types.Basic)
	return ok && basic.Kind() == types.Uint8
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

func structOptionValue(named *types.Named) types.Type {
	st, ok := named.Underlying().(*types.Struct)
	if !ok || st.NumFields() != 2 {
		return nil
	}
	var valueType types.Type
	hasValue := false
	hasPresent := false
	for i := range st.NumFields() {
		f := st.Field(i)
		if !f.Exported() || f.Embedded() {
			return nil
		}
		switch f.Name() {
		case "Value":
			valueType = f.Type()
			hasValue = true
		case "Present":
			basic, ok := f.Type().Underlying().(*types.Basic)
			if !ok || basic.Kind() != types.Bool {
				return nil
			}
			hasPresent = true
		default:
			return nil
		}
	}
	if !hasValue || !hasPresent {
		return nil
	}
	return valueType
}

func (t *TypeRef) minWireSize() int {
	return t.minWireSizeSeen(map[int]bool{})
}

func (t *TypeRef) minWireSizeSeen(seen map[int]bool) int {
	if t == nil || seen[t.ID] {
		return 0
	}
	seen[t.ID] = true
	defer delete(seen, t.ID)
	switch t.Kind {
	case KindBool, KindInt8, KindUint8, KindOption:
		return 1
	case KindInt16, KindUint16:
		return 2
	case KindInt32, KindUint32, KindFloat32, KindString, KindBytes, KindSlice, KindMap, KindUnion:
		return 4
	case KindInt64, KindUint64, KindInt, KindUint, KindFloat64, KindHandle:
		return 8
	case KindStruct:
		sum := 0
		for _, f := range t.Struct.Fields {
			sum += f.Type.minWireSizeSeen(seen)
		}
		return sum
	}
	return 0
}

func (t *TypeRef) hasHandle() bool {
	return t.hasHandleSeen(map[int]bool{})
}

func (t *TypeRef) hasHandleSeen(seen map[int]bool) bool {
	if t == nil || seen[t.ID] {
		return false
	}
	seen[t.ID] = true
	switch t.Kind {
	case KindHandle:
		return true
	case KindSlice, KindOption:
		return t.Elem.hasHandleSeen(seen)
	case KindMap:
		return t.KeyType.hasHandleSeen(seen) || t.Elem.hasHandleSeen(seen)
	case KindStruct:
		for _, f := range t.Struct.Fields {
			if f.Type.hasHandleSeen(seen) {
				return true
			}
		}
	case KindUnion:
		for _, v := range t.Union.Variants {
			if v.Type.hasHandleSeen(seen) {
				return true
			}
		}
	}
	return false
}

func (t *TypeRef) isSensitive() bool {
	return t.isSensitiveSeen(map[int]bool{})
}

func (t *TypeRef) isSensitiveSeen(seen map[int]bool) bool {
	if t == nil || seen[t.ID] {
		return false
	}
	if t.DirectSensitive {
		return true
	}
	seen[t.ID] = true
	switch t.Kind {
	case KindHandle:
		return t.Handle != nil && t.Handle.Sensitive
	case KindSlice, KindOption:
		return t.Elem.isSensitiveSeen(seen)
	case KindMap:
		return t.KeyType.isSensitiveSeen(seen) || t.Elem.isSensitiveSeen(seen)
	case KindStruct:
		if t.Struct.Sensitive {
			return true
		}
		for _, f := range t.Struct.Fields {
			if f.Type.isSensitiveSeen(seen) {
				return true
			}
		}
	case KindUnion:
		if t.Union.Sensitive {
			return true
		}
		for _, v := range t.Union.Variants {
			if v.Type.isSensitiveSeen(seen) {
				return true
			}
		}
	}
	return false
}

func lowerFirst(s string) string {
	if s == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

func upperFirst(s string) string {
	if s == "" {
		return ""
	}
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

func mobileFixedSliceMethod(k TypeKind) (string, bool) {
	switch k {
	case KindBool:
		return "boolSlice", true
	case KindInt8:
		return "i8Slice", true
	case KindUint8:
		return "u8Slice", true
	case KindInt16:
		return "i16Slice", true
	case KindUint16:
		return "u16Slice", true
	case KindInt32:
		return "i32Slice", true
	case KindUint32:
		return "u32Slice", true
	case KindInt64, KindInt:
		return "i64Slice", true
	case KindUint64, KindUint:
		return "u64Slice", true
	case KindFloat32:
		return "f32Slice", true
	case KindFloat64:
		return "f64Slice", true
	default:
		return "", false
	}
}

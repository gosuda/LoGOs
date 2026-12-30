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
			delete(b.resolvingOptions[key], "")
			delete(b.resolvingOptions, key)
		}
	}, nil
}

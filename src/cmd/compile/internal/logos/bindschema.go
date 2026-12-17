// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package logos

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"cmd/internal/logos/bindir"
)

const maxBindTypeDepth = 32

// BindDirectives holds source-comment annotations extracted for logos bind.
type BindDirectives struct {
	SensitiveTypes map[string]bool
	SensitiveFuncs map[string]bool
}

type bindExtractor struct {
	pkg        *types2.Package
	isLogos    bool
	directives BindDirectives
	handles    map[string]*types2.Named
	unions     map[string]*types2.Named
	structs    map[string]*types2.Named
	skipped    []bindir.SkippedDecl
}

// ScanBindDirectives scans leading comment blocks of top-level type and
// function declarations for //logos:sensitive markers.
func ScanBindDirectives(files []*syntax.File, sources map[*syntax.File][]byte) BindDirectives {
	d := BindDirectives{
		SensitiveTypes: make(map[string]bool),
		SensitiveFuncs: make(map[string]bool),
	}
	for _, file := range files {
		raw := sources[file]
		if len(raw) == 0 {
			continue
		}
		lines := bytes.Split(raw, []byte("\n"))
		for _, decl := range file.DeclList {
			switch td := decl.(type) {
			case *syntax.TypeDecl:
				if td.Name != nil && hasSensitiveCommentAbove(lines, int(td.Pos().Line())) {
					d.SensitiveTypes[td.Name.Value] = true
				}
			case *syntax.FuncDecl:
				recordSensitiveFunc(&d, lines, td)
			case *syntax.ConstFuncDecl:
				if td.Func != nil {
					recordSensitiveFunc(&d, lines, td.Func)
				}
			}
		}
	}
	return d
}

func recordSensitiveFunc(d *BindDirectives, lines [][]byte, fd *syntax.FuncDecl) {
	if fd == nil || fd.Name == nil {
		return
	}
	if !hasSensitiveCommentAbove(lines, int(fd.Pos().Line())) {
		return
	}
	key := fd.Name.Value
	if fd.Recv != nil && fd.Recv.Type != nil {
		if recv := recvBaseType(fd.Recv.Type); recv != "" {
			key = recv + "." + key
		}
	}
	d.SensitiveFuncs[key] = true
}

func hasSensitiveCommentAbove(lines [][]byte, declLine1Based int) bool {
	idx := declLine1Based - 2 // line immediately above decl (0-based)
	for idx >= 0 {
		trimmed := strings.TrimSpace(string(lines[idx]))
		if !strings.HasPrefix(trimmed, "//") {
			break
		}
		directive := strings.TrimSpace(strings.TrimPrefix(trimmed, "//"))
		if directive == "logos:sensitive" || strings.HasPrefix(directive, "logos:sensitive ") {
			return true
		}
		idx--
	}
	return false
}

// WriteBindSchema marshals schema as indented JSON to path.
func WriteBindSchema(schema *bindir.Schema, path string) error {
	data, err := json.MarshalIndent(schema, "", "\t")
	if err != nil {
		return fmt.Errorf("marshal bind schema: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write bind schema: %w", err)
	}
	return nil
}

// ApplyBindEscapeFacts promotes synchronous non-escaping const []byte
// parameters to ZeroCopy using post-escape parameter non-escape masks keyed by
// "Func" or "Handle.Method".
func ApplyBindEscapeFacts(schema *bindir.Schema, noEscape map[string][]bool) {
	if schema == nil || len(noEscape) == 0 {
		return
	}
	applyToFunc := func(key string, fd *bindir.FuncDecl) {
		if fd.HasContext || fd.Stream != nil {
			return
		}
		mask, ok := noEscape[key]
		if !ok {
			return
		}
		for i := range fd.Params {
			if !fd.Params[i].ConstViewBytes {
				continue
			}
			if i < len(mask) && mask[i] {
				fd.Params[i].ZeroCopy = true
			}
		}
	}
	for i := range schema.Functions {
		applyToFunc(schema.Functions[i].Name, &schema.Functions[i])
	}
	for hi := range schema.Handles {
		hName := schema.Handles[hi].Name
		for mi := range schema.Handles[hi].Methods {
			m := &schema.Handles[hi].Methods[mi]
			applyToFunc(hName+"."+m.Name, m)
		}
	}
}

// ExtractBindSchema builds a deterministic bindir.Schema from a type-checked package.
func ExtractBindSchema(pkg *types2.Package, isLogos bool) *bindir.Schema {
	return ExtractBindSchemaWithDirectives(pkg, isLogos, BindDirectives{})
}

// ExtractBindSchemaWithDirectives builds a bindir.Schema incorporating comment directives.
func ExtractBindSchemaWithDirectives(pkg *types2.Package, isLogos bool, directives BindDirectives) *bindir.Schema {
	ex := &bindExtractor{
		pkg:        pkg,
		isLogos:    isLogos,
		directives: directives,
		handles:    make(map[string]*types2.Named),
		unions:     make(map[string]*types2.Named),
		structs:    make(map[string]*types2.Named),
	}
	out := &bindir.Schema{
		PackageName:  pkg.Name(),
		ImportPath:   pkg.Path(),
		LogosPackage: isLogos,
	}

	scope := pkg.Scope()
	names := scope.Names()

	// Pass 1: classify named types declared in pkg.
	for _, name := range names {
		obj := scope.Lookup(name)
		tn, ok := obj.(*types2.TypeName)
		if !ok || !tn.Exported() || tn.IsAlias() {
			continue
		}
		named, ok := tn.Type().(*types2.Named)
		if !ok {
			continue
		}
		if named.TypeParams().Len() > 0 {
			ex.skip(name, "generic type declaration requires concrete instantiation")
			continue
		}
		if terms, isUnion := types2.LogosUnionTerms(named); isUnion && len(terms) > 0 {
			ex.unions[name] = named
			continue
		}
		if st, ok := named.Underlying().(*types2.Struct); ok {
			if isHandleStruct(named, st) {
				ex.handles[name] = named
			} else {
				ex.structs[name] = named
			}
		}
	}

	// Pass 2: validate value structs and demote structs with unbindable fields.
	for changed := true; changed; {
		changed = false
		for _, name := range sortedKeys(ex.structs) {
			named := ex.structs[name]
			st := named.Underlying().(*types2.Struct)
			if _, err := ex.extractStructFields(st); err != nil {
				delete(ex.structs, name)
				ex.handles[name] = named
				changed = true
			}
		}
	}

	// Pass 3: emit validated structs.
	for _, name := range sortedKeys(ex.structs) {
		st := ex.structs[name].Underlying().(*types2.Struct)
		fields, err := ex.extractStructFields(st)
		if err != nil {
			ex.skip(name, err.Error())
			continue
		}
		out.Structs = append(out.Structs, bindir.StructDecl{
			Name:      name,
			Fields:    fields,
			Sensitive: directives.SensitiveTypes[name],
		})
	}

	// Pass 4: emit validated closed unions.
	for _, name := range sortedKeys(ex.unions) {
		named := ex.unions[name]
		ud, err := ex.extractUnion(name, named)
		if err != nil {
			delete(ex.unions, name)
			ex.skip(name, err.Error())
			continue
		}
		out.Unions = append(out.Unions, ud)
	}

	// Pass 5: emit handles and their exported methods.
	for _, name := range sortedKeys(ex.handles) {
		named := ex.handles[name]
		hd := bindir.HandleDecl{Name: name}
		var methods []bindir.FuncDecl
		for i := range named.NumMethods() {
			m := named.Method(i)
			if !m.Exported() || isAutoSerializerMethod(m.Name()) {
				continue
			}
			sig := m.Type().(*types2.Signature)
			fd, err := ex.extractSignature(m.Name(), sig, true)
			if err != nil {
				ex.skip(name+"."+m.Name(), err.Error())
				continue
			}
			fd.Sensitive = directives.SensitiveFuncs[name+"."+m.Name()]
			methods = append(methods, fd)
		}
		slices.SortFunc(methods, func(a, b bindir.FuncDecl) int {
			return strings.Compare(a.Name, b.Name)
		})
		hd.Methods = methods
		out.Handles = append(out.Handles, hd)
	}

	// Pass 6: emit top-level exported functions.
	for _, name := range names {
		obj := scope.Lookup(name)
		fn, ok := obj.(*types2.Func)
		if !ok || !fn.Exported() {
			continue
		}
		if pkg.Name() == "main" && name == "main" {
			continue
		}
		sig, ok := fn.Type().(*types2.Signature)
		if !ok || sig.Recv() != nil {
			continue
		}
		fd, err := ex.extractSignature(name, sig, false)
		if err != nil {
			ex.skip(name, err.Error())
			continue
		}
		fd.Sensitive = directives.SensitiveFuncs[name]
		out.Functions = append(out.Functions, fd)
	}

	out.Skipped = ex.skipped
	return out
}

func (ex *bindExtractor) skip(name, reason string) {
	ex.skipped = append(ex.skipped, bindir.SkippedDecl{Name: name, Reason: reason})
}

func isHandleStruct(named *types2.Named, st *types2.Struct) bool {
	for i := range st.NumFields() {
		if !st.Field(i).Exported() {
			return true
		}
	}
	for i := range named.NumMethods() {
		m := named.Method(i)
		if m.Exported() && !isAutoSerializerMethod(m.Name()) {
			return true
		}
	}
	return false
}

func isAutoSerializerMethod(name string) bool {
	switch name {
	case "MarshalJSON", "UnmarshalJSON", "MarshalBinary", "UnmarshalBinary", "AppendBinary":
		return true
	default:
		return false
	}
}

func (ex *bindExtractor) extractStructFields(st *types2.Struct) ([]bindir.FieldDecl, error) {
	var fields []bindir.FieldDecl
	for i := range st.NumFields() {
		f := st.Field(i)
		if !f.Exported() {
			return nil, fmt.Errorf("field %s is unexported", f.Name())
		}
		if f.Embedded() {
			return nil, fmt.Errorf("embedded field %s is unsupported in value DTO", f.Name())
		}
		if isJSONSkippedTag(st.Tag(i)) {
			continue
		}
		tr, err := ex.mapType(f.Type(), 0)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", f.Name(), err)
		}
		if containsHandleRef(tr) {
			return nil, fmt.Errorf("field %s holds stateful handle reference", f.Name())
		}
		fields = append(fields, bindir.FieldDecl{
			Name: f.Name(),
			Type: tr,
		})
	}
	return fields, nil
}

func (ex *bindExtractor) extractUnion(name string, named *types2.Named) (bindir.UnionDecl, error) {
	terms, ok := types2.LogosUnionTerms(named)
	if !ok || len(terms) == 0 {
		return bindir.UnionDecl{}, errors.New("not a closed union")
	}
	used := make(map[string]int, len(terms))
	variants := make([]bindir.UnionVariant, 0, len(terms))
	for _, term := range terms {
		tr, err := ex.mapType(term, 0)
		if err != nil {
			return bindir.UnionDecl{}, fmt.Errorf("union member %s: %w", types2.TypeString(term, nil), err)
		}
		if tr.Kind == bindir.KindOption || tr.Kind == bindir.KindUnion || containsHandleRef(tr) {
			return bindir.UnionDecl{}, fmt.Errorf("union member %s must be a concrete value type", types2.TypeString(term, nil))
		}
		vname := unionVariantName(tr)
		used[vname]++
		if used[vname] > 1 {
			vname = vname + strconv.Itoa(used[vname])
		}
		variants = append(variants, bindir.UnionVariant{
			Name: vname,
			Type: tr,
		})
	}
	return bindir.UnionDecl{
		Name:     name,
		Variants: variants,
	}, nil
}

func unionVariantName(tr bindir.TypeRef) string {
	switch tr.Kind {
	case bindir.KindStruct:
		return tr.Name
	case bindir.KindNonNilPtr:
		if tr.Elem != nil {
			return "Ptr" + unionVariantName(*tr.Elem)
		}
	case bindir.KindBool:
		return "Bool"
	case bindir.KindInt:
		if tr.Bits == 0 {
			return "Int"
		}
		return "Int" + strconv.Itoa(tr.Bits)
	case bindir.KindUint:
		if tr.Bits == 0 {
			return "Uint"
		}
		return "Uint" + strconv.Itoa(tr.Bits)
	case bindir.KindFloat32:
		return "Float32"
	case bindir.KindFloat64:
		return "Float64"
	case bindir.KindString:
		return "String"
	case bindir.KindBytes:
		return "Bytes"
	case bindir.KindSlice:
		if tr.Elem != nil {
			return "SliceOf" + unionVariantName(*tr.Elem)
		}
	}
	return bindir.DefaultPrefix(string(tr.Kind))
}

func (ex *bindExtractor) extractSignature(name string, sig *types2.Signature, isMethod bool) (bindir.FuncDecl, error) {
	if sig.TypeParams().Len() > 0 || sig.RecvTypeParams().Len() > 0 {
		return bindir.FuncDecl{}, errors.New("generic function requires concrete instantiation")
	}
	fd := bindir.FuncDecl{
		Name:     name,
		Variadic: sig.Variadic(),
	}
	if isMethod && sig.Recv() != nil {
		_, isPtr := types2.Unalias(sig.Recv().Type()).(*types2.Pointer)
		fd.ValueRec = !isPtr
	}
	params := sig.Params()
	startIdx := 0
	if params.Len() > 0 && isContextType(params.At(0).Type()) {
		fd.HasContext = true
		startIdx = 1
	}
	for i := startIdx; i < params.Len(); i++ {
		p := params.At(i)
		if isContextType(p.Type()) {
			return bindir.FuncDecl{}, errors.New("context.Context must be the first parameter")
		}
		pname := p.Name()
		if pname == "" || pname == "_" {
			pname = "arg" + strconv.Itoa(i-startIdx)
		}
		tr, err := ex.mapType(p.Type(), 0)
		if err != nil {
			return bindir.FuncDecl{}, fmt.Errorf("parameter %s: %w", pname, err)
		}
		fd.Params = append(fd.Params, bindir.ParamDecl{
			Name:           pname,
			Type:           tr,
			ConstViewBytes: ex.isLogos && isConstViewByteSlice(p.Type()),
		})
	}

	results := sig.Results()
	resEnd := results.Len()
	if resEnd > 0 && isErrorType(results.At(resEnd-1).Type()) {
		fd.HasError = true
		resEnd--
	}
	if resEnd == 1 {
		if stream, ok, err := ex.extractStreamResult(results.At(0).Type()); ok || err != nil {
			if err != nil {
				return bindir.FuncDecl{}, err
			}
			fd.Stream = stream
			return fd, nil
		}
	}
	for i := range resEnd {
		r := results.At(i)
		if isErrorType(r.Type()) {
			return bindir.FuncDecl{}, errors.New("error result must appear only in final position")
		}
		tr, err := ex.mapType(r.Type(), 0)
		if err != nil {
			return bindir.FuncDecl{}, fmt.Errorf("result %d: %w", i, err)
		}
		fd.Results = append(fd.Results, tr)
	}
	return fd, nil
}

func (ex *bindExtractor) extractStreamResult(t types2.Type) (*bindir.StreamDecl, bool, error) {
	t = types2.Unalias(unwrapReadonlyView(t))
	if opt, ok := t.(*types2.Option); ok {
		t = types2.Unalias(unwrapReadonlyView(opt.Elem))
	}
	named, ok := t.(*types2.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil || named.Obj().Pkg().Path() != "iter" {
		return nil, false, nil
	}
	targs := named.TypeArgs()
	switch named.Obj().Name() {
	case "Seq":
		if targs.Len() != 1 {
			return nil, false, errors.New("invalid iter.Seq instantiation")
		}
		item, err := ex.mapType(targs.At(0), 0)
		if err != nil {
			return nil, false, fmt.Errorf("iter.Seq item: %w", err)
		}
		if containsHandleRef(item) {
			return nil, false, errors.New("iter.Seq of stateful handles is unsupported")
		}
		return &bindir.StreamDecl{Item: item, HasError: false}, true, nil
	case "Seq2":
		if targs.Len() != 2 {
			return nil, false, errors.New("invalid iter.Seq2 instantiation")
		}
		errArg := types2.Unalias(unwrapReadonlyView(targs.At(1)))
		if opt, ok := errArg.(*types2.Option); ok {
			errArg = types2.Unalias(unwrapReadonlyView(opt.Elem))
		}
		if !isErrorType(errArg) {
			return nil, false, errors.New("iter.Seq2 second type argument must be error for mobile streaming")
		}
		item, err := ex.mapType(targs.At(0), 0)
		if err != nil {
			return nil, false, fmt.Errorf("iter.Seq2 item: %w", err)
		}
		if containsHandleRef(item) {
			return nil, false, errors.New("iter.Seq2 of stateful handles is unsupported")
		}
		return &bindir.StreamDecl{Item: item, HasError: true}, true, nil
	default:
		return nil, false, nil
	}
}

func (ex *bindExtractor) mapType(t types2.Type, depth int) (bindir.TypeRef, error) {
	if depth > maxBindTypeDepth {
		return bindir.TypeRef{}, errors.New("type exceeds maximum nesting depth")
	}
	t = unwrapReadonlyView(t)
	t = types2.Unalias(t)

	if opt, ok := asOptionType(t); ok {
		elem := unwrapReadonlyView(types2.Unalias(opt.Elem))
		if ptr, isPtr := elem.(*types2.Pointer); isPtr {
			if hName, isHandle := ex.namedInPkg(ptr.Elem(), ex.handles); isHandle {
				return bindir.TypeRef{
					Kind:     bindir.KindHandle,
					Name:     hName,
					Nullable: true,
				}, nil
			}
			inner, err := ex.mapType(ptr.Elem(), depth+1)
			if err != nil {
				return bindir.TypeRef{}, err
			}
			return bindir.TypeRef{
				Kind:  bindir.KindOption,
				Elem:  &inner,
				Bare:  true,
				GoPtr: true,
			}, nil
		}
		inner, err := ex.mapType(opt.Elem, depth+1)
		if err != nil {
			return bindir.TypeRef{}, err
		}
		return bindir.TypeRef{
			Kind: bindir.KindOption,
			Elem: &inner,
			Bare: types2.LogosOptionIsBare(opt.Elem),
		}, nil
	}

	if named, ok := t.(*types2.Named); ok {
		if named.Obj().Pkg() == ex.pkg {
			name := named.Obj().Name()
			if _, ok := ex.structs[name]; ok {
				return bindir.TypeRef{Kind: bindir.KindStruct, Name: name}, nil
			}
			if _, ok := ex.unions[name]; ok {
				return bindir.TypeRef{Kind: bindir.KindUnion, Name: name}, nil
			}
			if _, ok := ex.handles[name]; ok {
				return bindir.TypeRef{}, fmt.Errorf("handle type %s must be passed by pointer", name)
			}
		}
		if _, isBasic := named.Underlying().(*types2.Basic); !isBasic || named.Obj().Pkg() != nil {
			return bindir.TypeRef{}, fmt.Errorf("unsupported named type %s", types2.TypeString(t, nil))
		}
	}

	switch u := t.(type) {
	case *types2.Basic:
		return mapBasicType(u)
	case *types2.Pointer:
		if hName, isHandle := ex.namedInPkg(u.Elem(), ex.handles); isHandle {
			return bindir.TypeRef{
				Kind:     bindir.KindHandle,
				Name:     hName,
				Nullable: !ex.isLogos,
			}, nil
		}
		inner, err := ex.mapType(u.Elem(), depth+1)
		if err != nil {
			return bindir.TypeRef{}, err
		}
		if containsHandleRef(inner) || inner.Kind == bindir.KindOption || inner.Kind == bindir.KindNonNilPtr {
			return bindir.TypeRef{}, fmt.Errorf("unsupported pointer element %s", types2.TypeString(u.Elem(), nil))
		}
		if ex.isLogos {
			return bindir.TypeRef{
				Kind: bindir.KindNonNilPtr,
				Elem: &inner,
			}, nil
		}
		return bindir.TypeRef{
			Kind:  bindir.KindOption,
			Elem:  &inner,
			Bare:  true,
			GoPtr: true,
		}, nil
	case *types2.Slice:
		elem := types2.Unalias(unwrapReadonlyView(u.Elem()))
		if b, ok := elem.(*types2.Basic); ok && b.Kind() == types2.Uint8 && isBuiltinType(u.Elem()) {
			return bindir.TypeRef{Kind: bindir.KindBytes}, nil
		}
		inner, err := ex.mapType(u.Elem(), depth+1)
		if err != nil {
			return bindir.TypeRef{}, err
		}
		if containsHandleRef(inner) {
			return bindir.TypeRef{}, errors.New("slice of handles is unsupported")
		}
		return bindir.TypeRef{Kind: bindir.KindSlice, Elem: &inner}, nil
	case *types2.Array:
		if u.Len() < 0 {
			return bindir.TypeRef{}, errors.New("invalid array length")
		}
		inner, err := ex.mapType(u.Elem(), depth+1)
		if err != nil {
			return bindir.TypeRef{}, err
		}
		if containsHandleRef(inner) {
			return bindir.TypeRef{}, errors.New("array of handles is unsupported")
		}
		return bindir.TypeRef{Kind: bindir.KindArray, Len: int(u.Len()), Elem: &inner}, nil
	case *types2.Map:
		keyRef, err := ex.mapType(u.Key(), depth+1)
		if err != nil {
			return bindir.TypeRef{}, fmt.Errorf("map key: %w", err)
		}
		if keyRef.Kind != bindir.KindString && keyRef.Kind != bindir.KindInt && keyRef.Kind != bindir.KindUint {
			return bindir.TypeRef{}, fmt.Errorf("map key must be string or integer, got %s", keyRef.Kind)
		}
		valRef, err := ex.mapType(u.Elem(), depth+1)
		if err != nil {
			return bindir.TypeRef{}, fmt.Errorf("map value: %w", err)
		}
		if containsHandleRef(valRef) {
			return bindir.TypeRef{}, errors.New("map of handles is unsupported")
		}
		return bindir.TypeRef{Kind: bindir.KindMap, Key: &keyRef, Elem: &valRef}, nil
	}

	return bindir.TypeRef{}, fmt.Errorf("unsupported type %s", types2.TypeString(t, nil))
}

func mapBasicType(b *types2.Basic) (bindir.TypeRef, error) {
	switch b.Kind() {
	case types2.Bool:
		return bindir.TypeRef{Kind: bindir.KindBool}, nil
	case types2.Int:
		return bindir.TypeRef{Kind: bindir.KindInt, Bits: 0}, nil
	case types2.Int8:
		return bindir.TypeRef{Kind: bindir.KindInt, Bits: 8}, nil
	case types2.Int16:
		return bindir.TypeRef{Kind: bindir.KindInt, Bits: 16}, nil
	case types2.Int32:
		return bindir.TypeRef{Kind: bindir.KindInt, Bits: 32}, nil
	case types2.Int64:
		return bindir.TypeRef{Kind: bindir.KindInt, Bits: 64}, nil
	case types2.Uint:
		return bindir.TypeRef{Kind: bindir.KindUint, Bits: 0}, nil
	case types2.Uint8:
		return bindir.TypeRef{Kind: bindir.KindUint, Bits: 8}, nil
	case types2.Uint16:
		return bindir.TypeRef{Kind: bindir.KindUint, Bits: 16}, nil
	case types2.Uint32:
		return bindir.TypeRef{Kind: bindir.KindUint, Bits: 32}, nil
	case types2.Uint64:
		return bindir.TypeRef{Kind: bindir.KindUint, Bits: 64}, nil
	case types2.Float32:
		return bindir.TypeRef{Kind: bindir.KindFloat32}, nil
	case types2.Float64:
		return bindir.TypeRef{Kind: bindir.KindFloat64}, nil
	case types2.String:
		return bindir.TypeRef{Kind: bindir.KindString}, nil
	default:
		return bindir.TypeRef{}, fmt.Errorf("unsupported basic type %s", b.Name())
	}
}

func isContextType(t types2.Type) bool {
	t = types2.Unalias(unwrapReadonlyView(t))
	if opt, ok := t.(*types2.Option); ok {
		t = types2.Unalias(unwrapReadonlyView(opt.Elem))
	}
	named, ok := t.(*types2.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	return named.Obj().Pkg().Path() == "context" && named.Obj().Name() == "Context"
}

func isConstViewByteSlice(t types2.Type) bool {
	cv := constAsView(t)
	if cv == nil {
		return false
	}
	sl, ok := types2.Unalias(cv.Elem).(*types2.Slice)
	if !ok {
		return false
	}
	b, ok := types2.Unalias(sl.Elem()).(*types2.Basic)
	return ok && b.Kind() == types2.Uint8 && isBuiltinType(sl.Elem())
}

func (ex *bindExtractor) namedInPkg(t types2.Type, table map[string]*types2.Named) (string, bool) {
	t = types2.Unalias(unwrapReadonlyView(t))
	named, ok := t.(*types2.Named)
	if !ok || named.Obj().Pkg() != ex.pkg {
		return "", false
	}
	name := named.Obj().Name()
	_, found := table[name]
	return name, found
}

func unwrapReadonlyView(t types2.Type) types2.Type {
	for t != nil {
		if cv := constAsView(t); cv != nil {
			t = cv.Elem
			continue
		}
		if rd, ok := types2.Unalias(t).(*types2.ReadonlyDescendants); ok {
			t = rd.Elem
			continue
		}
		break
	}
	return t
}

func asOptionType(t types2.Type) (*types2.Option, bool) {
	if opt, ok := t.(*types2.Option); ok {
		return opt, true
	}
	if named, ok := t.(*types2.Named); ok {
		if opt, ok := named.Underlying().(*types2.Option); ok {
			return opt, true
		}
	}
	return nil, false
}

func isBuiltinType(t types2.Type) bool {
	if named, ok := types2.Unalias(t).(*types2.Named); ok {
		return named.Obj().Pkg() == nil
	}
	return true
}

func isErrorType(t types2.Type) bool {
	errObj := types2.Universe.Lookup("error")
	return errObj != nil && types2.Identical(t, errObj.Type())
}

func containsHandleRef(tr bindir.TypeRef) bool {
	if tr.Kind == bindir.KindHandle {
		return true
	}
	if tr.Key != nil && containsHandleRef(*tr.Key) {
		return true
	}
	if tr.Elem != nil && containsHandleRef(*tr.Elem) {
		return true
	}
	return false
}

func isJSONSkippedTag(rawTag string) bool {
	for rawTag != "" {
		rawTag = strings.TrimLeft(rawTag, " ")
		i := 0
		for i < len(rawTag) && rawTag[i] > ' ' && rawTag[i] != ':' && rawTag[i] != '"' && rawTag[i] != 0x7f {
			i++
		}
		if i == 0 || i+1 >= len(rawTag) || rawTag[i] != ':' || rawTag[i+1] != '"' {
			return false
		}
		key := rawTag[:i]
		rest := rawTag[i+1:]
		j := 1
		for j < len(rest) && rest[j] != '"' {
			if rest[j] == '\\' {
				j++
			}
			j++
		}
		if j >= len(rest) {
			return false
		}
		if key == "json" {
			val, err := strconv.Unquote(rest[:j+1])
			return err == nil && val == "-"
		}
		rawTag = rest[j+1:]
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

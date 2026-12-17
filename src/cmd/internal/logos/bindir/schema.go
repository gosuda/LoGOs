// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package bindir defines the intermediate schema shared between the
// compiler's -logos.mode=bind extractor and cmd/go's logos bind generator.
package bindir

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// TypeKind classifies a bindable type across the FFI wire boundary.
type TypeKind string

const (
	KindBool      TypeKind = "bool"
	KindInt       TypeKind = "int"
	KindUint      TypeKind = "uint"
	KindFloat32   TypeKind = "float32"
	KindFloat64   TypeKind = "float64"
	KindString    TypeKind = "string"
	KindBytes     TypeKind = "bytes"
	KindSlice     TypeKind = "slice"
	KindArray     TypeKind = "array"
	KindMap       TypeKind = "map"
	KindOption    TypeKind = "option"
	KindNonNilPtr TypeKind = "nonnil_ptr"
	KindStruct    TypeKind = "struct"
	KindUnion     TypeKind = "union"
	KindHandle    TypeKind = "handle"
)

// FFI status codes shared across generated CGo bridges, Swift callers,
// Kotlin/JNI callers, and foreign C/Python harnesses.
const (
	StatusOK        int32 = 0
	StatusError     int32 = 1
	StatusPanic     int32 = 2
	StatusBadHandle int32 = 3
)

// WireVersion is the leading version byte of serialized struct values,
// matching SPEC Sec 10.3.
const WireVersion byte = 0x01

// MobileProfile selects runtime memory/CPU tuning emitted into mobile bridges.
const (
	ProfileNone      = "none"
	ProfileApp       = "app"
	ProfileExtension = "extension"
)

// TypeRef describes one bindable type expression.
type TypeRef struct {
	Kind     TypeKind `json:"kind"`
	Bits     int      `json:"bits,omitempty"`
	Len      int      `json:"len,omitempty"`
	Name     string   `json:"name,omitempty"`
	Elem     *TypeRef `json:"elem,omitempty"`
	Key      *TypeRef `json:"key,omitempty"`
	Bare     bool     `json:"bare,omitempty"`
	GoPtr    bool     `json:"go_ptr,omitempty"`
	Nullable bool     `json:"nullable,omitempty"`
}

// FieldDecl describes one exported field of a value struct in declaration order.
type FieldDecl struct {
	Name string  `json:"name"`
	Type TypeRef `json:"type"`
}

// StructDecl describes an exported value struct serialized across the wire.
type StructDecl struct {
	Name      string      `json:"name"`
	Fields    []FieldDecl `json:"fields"`
	Sensitive bool        `json:"sensitive,omitempty"`
}

// UnionVariant describes one member arm of a closed union interface.
type UnionVariant struct {
	Name string  `json:"name"`
	Type TypeRef `json:"type"`
}

// UnionDecl describes an exported closed union interface.
type UnionDecl struct {
	Name     string         `json:"name"`
	Variants []UnionVariant `json:"variants"`
}

// ParamDecl describes one function or method parameter.
type ParamDecl struct {
	Name           string  `json:"name"`
	Type           TypeRef `json:"type"`
	ConstViewBytes bool    `json:"const_view_bytes,omitempty"`
	ZeroCopy       bool    `json:"zero_copy,omitempty"`
}

// StreamDecl describes an iter.Seq[T] or iter.Seq2[T, error] return sequence.
type StreamDecl struct {
	Item     TypeRef `json:"item"`
	HasError bool    `json:"has_error,omitempty"`
}

// FuncDecl describes an exported top-level function or handle method.
type FuncDecl struct {
	Name       string      `json:"name"`
	ValueRec   bool        `json:"value_rec,omitempty"`
	Variadic   bool        `json:"variadic,omitempty"`
	HasContext bool        `json:"has_context,omitempty"`
	Sensitive  bool        `json:"sensitive,omitempty"`
	Params     []ParamDecl `json:"params,omitempty"`
	Results    []TypeRef   `json:"results,omitempty"`
	Stream     *StreamDecl `json:"stream,omitempty"`
	HasError   bool        `json:"has_error,omitempty"`
}

// HandleDecl describes an exported stateful struct exposed via cgo.Handle.
type HandleDecl struct {
	Name    string     `json:"name"`
	Methods []FuncDecl `json:"methods,omitempty"`
}

// SkippedDecl records an exported declaration omitted from binding generation.
type SkippedDecl struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

// Schema holds the complete extracted mobile binding surface of one package.
type Schema struct {
	PackageName  string        `json:"package_name"`
	ImportPath   string        `json:"import_path"`
	LogosPackage bool          `json:"logos_package"`
	Structs      []StructDecl  `json:"structs,omitempty"`
	Unions       []UnionDecl   `json:"unions,omitempty"`
	Handles      []HandleDecl  `json:"handles,omitempty"`
	Functions    []FuncDecl    `json:"functions,omitempty"`
	Skipped      []SkippedDecl `json:"skipped,omitempty"`
}

// Validate checks structural invariants of s before code generation runs.
func (s *Schema) Validate() error {
	if s == nil {
		return errors.New("nil bind schema")
	}
	if s.PackageName == "" {
		return errors.New("bind schema missing package name")
	}
	if s.ImportPath == "" {
		return errors.New("bind schema missing import path")
	}
	methodCount := 0
	for _, h := range s.Handles {
		methodCount += len(h.Methods)
	}
	if len(s.Functions) == 0 && len(s.Handles) == 0 && len(s.Structs) == 0 && len(s.Unions) == 0 && methodCount == 0 {
		return fmt.Errorf("package %s has no bindable exported declarations", s.ImportPath)
	}
	return nil
}

// HasAsync reports whether any bound function or method accepts context.Context.
func (s *Schema) HasAsync() bool {
	for _, fn := range s.Functions {
		if fn.HasContext {
			return true
		}
	}
	for _, h := range s.Handles {
		for _, m := range h.Methods {
			if m.HasContext {
				return true
			}
		}
	}
	return false
}

// HasStreams reports whether any bound function or method returns iter.Seq / iter.Seq2.
func (s *Schema) HasStreams() bool {
	for _, fn := range s.Functions {
		if fn.Stream != nil {
			return true
		}
	}
	for _, h := range s.Handles {
		for _, m := range h.Methods {
			if m.Stream != nil {
				return true
			}
		}
	}
	return false
}

// IsCallSensitive reports whether fn or any struct it consumes/produces is marked sensitive.
func (s *Schema) IsCallSensitive(fn FuncDecl) bool {
	if fn.Sensitive {
		return true
	}
	sensStructs := make(map[string]bool, len(s.Structs))
	for _, st := range s.Structs {
		if st.Sensitive {
			sensStructs[st.Name] = true
		}
	}
	if len(sensStructs) == 0 {
		return false
	}
	var mentions func(tr TypeRef) bool
	mentions = func(tr TypeRef) bool {
		if tr.Kind == KindStruct && sensStructs[tr.Name] {
			return true
		}
		if tr.Key != nil && mentions(*tr.Key) {
			return true
		}
		if tr.Elem != nil && mentions(*tr.Elem) {
			return true
		}
		return false
	}
	for _, p := range fn.Params {
		if mentions(p.Type) {
			return true
		}
	}
	for _, r := range fn.Results {
		if mentions(r) {
			return true
		}
	}
	if fn.Stream != nil && mentions(fn.Stream.Item) {
		return true
	}
	return false
}

// HasZeroCopyParam reports whether fn is a synchronous, non-sensitive call
// with at least one escape-proven zero-copy const []byte parameter.
func (s *Schema) HasZeroCopyParam(fn FuncDecl) bool {
	if fn.HasContext || fn.Stream != nil || s.IsCallSensitive(fn) {
		return false
	}
	for _, p := range fn.Params {
		if p.Type.Kind == KindBytes && p.ZeroCopy {
			return true
		}
	}
	return false
}

// DefaultPrefix derives a clean C/Swift/Kotlin identifier prefix from pkgName.
func DefaultPrefix(pkgName string) string {
	var b strings.Builder
	upper := true
	for _, r := range pkgName {
		if unicode.IsLetter(r) || (b.Len() > 0 && unicode.IsDigit(r)) {
			if upper {
				b.WriteRune(unicode.ToUpper(r))
				upper = false
			} else {
				b.WriteRune(r)
			}
			continue
		}
		upper = true
	}
	if b.Len() == 0 {
		return "LogosBind"
	}
	return b.String()
}

// CSymbol returns the deterministic C export name for a generated entrypoint.
func CSymbol(prefix, handle, fn string) string {
	p := DefaultPrefix(prefix)
	if handle == "" {
		return p + "_Fn_" + fn
	}
	return p + "_Method_" + handle + "_" + fn
}

// CStreamNextSymbol returns the C export name that pulls the next stream item.
func CStreamNextSymbol(prefix, handle, fn string) string {
	p := DefaultPrefix(prefix)
	if handle == "" {
		return p + "_StreamNext_Fn_" + fn
	}
	return p + "_StreamNext_Method_" + handle + "_" + fn
}

// CStreamCloseSymbol returns the C export name that stops and releases a stream cursor.
func CStreamCloseSymbol(prefix string) string {
	return DefaultPrefix(prefix) + "_StreamClose"
}

// CNewTaskSymbol returns the C export name that allocates a cancelable task ID.
func CNewTaskSymbol(prefix string) string {
	return DefaultPrefix(prefix) + "_NewTask"
}

// CCancelTaskSymbol returns the C export name that cancels an active or queued task ID.
func CCancelTaskSymbol(prefix string) string {
	return DefaultPrefix(prefix) + "_CancelTask"
}

// CTrimMemorySymbol returns the C export name that triggers GC and releases OS memory.
func CTrimMemorySymbol(prefix string) string {
	return DefaultPrefix(prefix) + "_TrimMemory"
}

// CHandleDeleteSymbol returns the C export name that releases a handle type.
func CHandleDeleteSymbol(prefix, handle string) string {
	return DefaultPrefix(prefix) + "_HandleDelete_" + handle
}

// CFreeSymbol returns the C export name that zeroes and frees a C result buffer.
func CFreeSymbol(prefix string) string {
	return DefaultPrefix(prefix) + "_Free"
}

// LowerCamel converts an exported Go identifier such as "KeyID" or "HTTPURL"
// into idiomatic Swift/Kotlin lowerCamelCase ("keyID", "httpURL").
func LowerCamel(s string) string {
	if s == "" {
		return "value"
	}
	runes := []rune(s)
	if !unicode.IsUpper(runes[0]) {
		return s
	}
	upperRun := 0
	for upperRun < len(runes) && unicode.IsUpper(runes[upperRun]) {
		upperRun++
	}
	if upperRun == 1 {
		runes[0] = unicode.ToLower(runes[0])
		return string(runes)
	}
	if upperRun == len(runes) {
		return strings.ToLower(s)
	}
	for i := range upperRun - 1 {
		runes[i] = unicode.ToLower(runes[i])
	}
	return string(runes)
}

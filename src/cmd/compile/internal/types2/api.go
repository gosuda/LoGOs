// Copyright 2012 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package types2 declares the data types and implements
// the algorithms for type-checking of Go packages. Use
// Config.Check to invoke the type checker for a package.
// Alternatively, create a new type checker with NewChecker
// and invoke it incrementally by calling Checker.Files.
//
// Type-checking consists of several interdependent phases:
//
// Name resolution maps each identifier (syntax.Name) in the program to the
// language object (Object) it denotes.
// Use Info.{Defs,Uses,Implicits} for the results of name resolution.
//
// Constant folding computes the exact constant value (constant.Value)
// for every expression (syntax.Expr) that is a compile-time constant.
// Use Info.Types[expr].Value for the results of constant folding.
//
// Type inference computes the type (Type) of every expression (syntax.Expr)
// and checks for compliance with the language specification.
// Use Info.Types[expr].Type for the results of type inference.
package types2

import (
	"cmd/compile/internal/logos/ctfe"
	"cmd/compile/internal/syntax"
	"fmt"
	"go/constant"
	. "internal/types/errors"
	"strings"
)

// An Error describes a type-checking error; it implements the error interface.
// A "soft" error is an error that still permits a valid interpretation of a
// package (such as "unused variable"); "hard" errors may lead to unpredictable
// behavior if ignored.
type Error struct {
	Pos  syntax.Pos // error position
	Msg  string     // default error message, user-friendly
	Full string     // full error message, for debugging (may contain internal details)
	Soft bool       // if set, error is "soft"
	Code Code       // error code
}

// Error returns an error string formatted as follows:
// filename:line:column: message
func (err Error) Error() string {
	return fmt.Sprintf("%s: %s", err.Pos, err.Msg)
}

// FullError returns an error string like Error, buy it may contain
// type-checker internal details such as subscript indices for type
// parameters and more. Useful for debugging.
func (err Error) FullError() string {
	return fmt.Sprintf("%s: %s", err.Pos, err.Full)
}

// An ArgumentError holds an error associated with an argument index.
type ArgumentError struct {
	Index int
	Err   error
}

func (e *ArgumentError) Error() string { return e.Err.Error() }
func (e *ArgumentError) Unwrap() error { return e.Err }

// An Importer resolves import paths to Packages.
//
// CAUTION: This interface does not support the import of locally
// vendored packages. See https://golang.org/s/go15vendor.
// If possible, external implementations should implement ImporterFrom.
type Importer interface {
	// Import returns the imported package for the given import path.
	// The semantics is like for ImporterFrom.ImportFrom except that
	// dir and mode are ignored (since they are not present).
	Import(path string) (*Package, error)
}

// ImportMode is reserved for future use.
type ImportMode int

// An ImporterFrom resolves import paths to packages; it
// supports vendoring per https://golang.org/s/go15vendor.
// Use go/importer to obtain an ImporterFrom implementation.
type ImporterFrom interface {
	// Importer is present for backward-compatibility. Calling
	// Import(path) is the same as calling ImportFrom(path, "", 0);
	// i.e., locally vendored packages may not be found.
	// The types package does not call Import if an ImporterFrom
	// is present.
	Importer

	// ImportFrom returns the imported package for the given import
	// path when imported by a package file located in dir.
	// If the import failed, besides returning an error, ImportFrom
	// is encouraged to cache and return a package anyway, if one
	// was created. This will reduce package inconsistencies and
	// follow-on type checker errors due to the missing package.
	// The mode value must be 0; it is reserved for future use.
	// Two calls to ImportFrom with the same path and dir must
	// return the same package.
	ImportFrom(path, dir string, mode ImportMode) (*Package, error)
}

// A Config specifies the configuration for type checking.
// The zero value for Config is a ready-to-use default configuration.
type Config struct {
	// Context is the context used for resolving global identifiers. If nil, the
	// type checker will initialize this field with a newly created context.
	Context *Context

	// GoVersion describes the accepted Go language version. The string must
	// start with a prefix of the form "go%d.%d" (e.g. "go1.20", "go1.21rc1", or
	// "go1.21.0") or it must be empty; an empty string disables Go language
	// version checks. If the format is invalid, invoking the type checker will
	// result in an error.
	GoVersion string

	// If IgnoreFuncBodies is set, function bodies are not
	// type-checked.
	IgnoreFuncBodies bool

	// If FakeImportC is set, `import "C"` (for packages requiring Cgo)
	// declares an empty "C" package and errors are omitted for qualified
	// identifiers referring to package C (which won't find an object).
	// This feature is intended for the standard library cmd/api tool.
	//
	// Caution: Effects may be unpredictable due to follow-on errors.
	//          Do not use casually!
	FakeImportC bool

	// If IgnoreBranchErrors is set, branch/label errors are ignored.
	IgnoreBranchErrors bool

	// If go115UsesCgo is set, the type checker expects the
	// _cgo_gotypes.go file generated by running cmd/cgo to be
	// provided as a package source file. Qualified identifiers
	// referring to package C will be resolved to cgo-provided
	// declarations within _cgo_gotypes.go.
	//
	// It is an error to set both FakeImportC and go115UsesCgo.
	go115UsesCgo bool

	// If Trace is set, a debug trace is printed to stdout.
	Trace bool

	// If Error != nil, it is called with each error found
	// during type checking; err has dynamic type Error.
	// Secondary errors (for instance, to enumerate all types
	// involved in an invalid recursive type declaration) have
	// error strings that start with a '\t' character.
	// If Error == nil, type-checking stops with the first
	// error found.
	Error func(err error)

	// An importer is used to import packages referred to from
	// import declarations.
	// If the installed importer implements ImporterFrom, the type
	// checker calls ImportFrom instead of Import.
	// The type checker reports an error if an importer is needed
	// but none was installed.
	Importer Importer

	// If Sizes != nil, it provides the sizing functions for package unsafe.
	// Otherwise SizesFor("gc", "amd64") is used instead.
	Sizes Sizes

	// If DisableUnusedImportCheck is set, packages are not checked
	// for unused imports.
	DisableUnusedImportCheck bool

	Logos bool // package sources are .lgo files

	// LogosUnions lets closed unions occupy value positions (SPEC Sec 2.3,
	// T-203.1). It is set for every check of a package of .lgo files,
	// including the recheck of lowered code, where Logos is off.
	LogosUnions bool

	// LogosCTFEMaxSteps bounds M5-S2 const evaluation (SPEC T-201,
	// T-102). Zero selects the default of 100,000 steps; configuration
	// MAY raise it through max_ctfe_steps.
	LogosCTFEMaxSteps int

	// LogosComptimeNodeLimit bounds one comptime instance chain: the
	// body nodes of every active instance plus the const-for iterations
	// checked under them. Zero selects 4096 nodes; the selected limit
	// comes from -logos.comptime_nodes.
	LogosComptimeNodeLimit int

	// LogosCtEject analyzes forwarding functions per instantiation like
	// comptime generics, so logos eject can print a concrete copy of each.
	LogosCtEject bool

	// LogosOwnedTypes carries exact-node owned-type descriptors for the
	// final recheck of native private-type support. Keys are
	// compiler-created nodes; type nodes carry a full descriptor while
	// literal and field-selector nodes register the zero descriptor.
	// Nil for the first user-source check and for plain Go checks.
	LogosOwnedTypes map[syntax.Expr]LogosOwnedType

	// These maps bind generated syntax nodes when the reduced declaration
	// is checked in its defining package.
	LogosCtTypes          map[syntax.Expr]Type
	LogosCtUses           map[*syntax.Name]Object
	LogosCtLocalTypes     map[*TypeName]*syntax.Name
	LogosCtImportConstMap func(path, name string) (LogosCtConstMap, bool)

	// LogosProvenReadonly carries sealed Good/Pure proofs by stable name
	// (pkgPath\x00T.M|(*T).M|func) from THAT first check to the lowered
	// recheck and any further rechecks of the same package in THIS
	// checkFiles invocation. Explicit invocation ownership: the producer
	// Config that logosRecheckHook receives holds the fresh map built
	// from THAT first-checked package; the irgen driver captures THAT
	// map into its invocation-local carry and passes it to each later
	// Config of the same package so the final package keeps unqueried
	// proofs for the Writer. No global handoff, no cache. Nil during
	// the first check, so the first check proves from bodies only;
	// populated post-first-check before lowering, honored only for
	// unavailable/skipped bodies during rechecks, plus a package-wide
	// after-check stamp onto each rechecked package before the Writer.
	// Never holds generic instances (Origin!=fn never collects/honors).
	// On no-recheck, error, or any other package the carry stays nil
	// and grants no fallback authority; only recheck passes stamp.
	LogosProvenReadonly map[string]bool

	// If a non-empty ErrorURL format string is provided, it is used
	// to format an error URL link that is appended to the first line
	// of an error message. ErrorURL must be a format string containing
	// exactly one "%s" format, e.g. "[go.dev/e/%s]".
	ErrorURL string
}

// Info holds result type information for a type-checked package.
// Only the information for which a map is provided is collected.
// If the package has type errors, the collected information may
// be incomplete.
type Info struct {
	// Types maps expressions to their types, and for constant
	// expressions, also their values. Invalid expressions are
	// omitted.
	//
	// For (possibly parenthesized) identifiers denoting built-in
	// functions, the recorded signatures are call-site specific:
	// if the call result is not a constant, the recorded type is
	// an argument-specific signature. Otherwise, the recorded type
	// is invalid.
	//
	// The Types map does not record the type of every identifier,
	// only those that appear where an arbitrary expression is
	// permitted. For instance:
	// - an identifier f in a selector expression x.f is found
	//   only in the Selections map;
	// - an identifier z in a variable declaration 'var z int'
	//   is found only in the Defs map;
	// - an identifier p denoting a package in a qualified
	//   identifier p.X is found only in the Uses map.
	//
	// Similarly, no type is recorded for the (synthetic) FuncType
	// node in a FuncDecl.Type field, since there is no corresponding
	// syntactic function type expression in the source in this case
	// Instead, the function type is found in the Defs.map entry for
	// the corresponding function declaration.
	Types map[syntax.Expr]TypeAndValue

	// If StoreTypesInSyntax is set, type information identical to
	// that which would be put in the Types map, will be set in
	// syntax.Expr.TypeAndValue (independently of whether Types
	// is nil or not).
	StoreTypesInSyntax bool

	// Instances maps identifiers denoting generic types or functions to their
	// type arguments and instantiated type.
	//
	// For example, Instances will map the identifier for 'T' in the type
	// instantiation T[int, string] to the type arguments [int, string] and
	// resulting instantiated *Named type. Given a generic function
	// func F[A any](A), Instances will map the identifier for 'F' in the call
	// expression F(int(1)) to the inferred type arguments [int], and resulting
	// instantiated *Signature.
	//
	// Invariant: Instantiating Uses[id].Type() with Instances[id].TypeArgs
	// results in an equivalent of Instances[id].Type.
	Instances map[*syntax.Name]Instance

	// Defs maps identifiers to the objects they define (including
	// package names, dots "." of dot-imports, and blank "_" identifiers).
	// For identifiers that do not denote objects (e.g., the package name
	// in package clauses, or symbolic variables t in t := x.(type) of
	// type switch headers), the corresponding objects are nil.
	//
	// For an embedded field, Defs returns the field *Var it defines.
	//
	// Invariant: Defs[id] == nil || Defs[id].Pos() == id.Pos()
	Defs map[*syntax.Name]Object

	// Uses maps identifiers to the objects they denote.
	//
	// For an embedded field, Uses returns the *TypeName it denotes.
	//
	// Invariant: Uses[id].Pos() != id.Pos()
	Uses map[*syntax.Name]Object

	// Implicits maps nodes to their implicitly declared objects, if any.
	// The following node and object types may appear:
	//
	//     node               declared object
	//
	//     *syntax.ImportDecl    *PkgName for imports without renames
	//     *syntax.CaseClause    type-specific *Var for each type switch case clause (incl. default)
	//     *syntax.Field         anonymous parameter *Var (incl. unnamed results)
	//
	Implicits map[syntax.Node]Object

	// Selections maps selector expressions (excluding qualified identifiers)
	// to their corresponding selections.
	Selections map[*syntax.SelectorExpr]*Selection

	// Scopes maps syntax.Nodes to the scopes they define. Package scopes are not
	// associated with a specific node but with all files belonging to a package.
	// Thus, the package scope can be found in the type-checked Package object.
	// Scopes nest, with the Universe scope being the outermost scope, enclosing
	// the package scope, which contains (one or more) files scopes, which enclose
	// function scopes which in turn enclose statement and function literal scopes.
	// Note that even though package-level functions are declared in the package
	// scope, the function scopes are embedded in the file scope of the file
	// containing the function declaration.
	//
	// The Scope of a function contains the declarations of any
	// type parameters, parameters, and named results, plus any
	// local declarations in the body block.
	// It is coextensive with the complete extent of the
	// function's syntax ([*ast.FuncDecl] or [*ast.FuncLit]).
	// The Scopes mapping does not contain an entry for the
	// function body ([*ast.BlockStmt]); the function's scope is
	// associated with the [*ast.FuncType].
	//
	// The following node types may appear in Scopes:
	//
	//     *syntax.File
	//     *syntax.FuncType
	//     *syntax.TypeDecl
	//     *syntax.BlockStmt
	//     *syntax.IfStmt
	//     *syntax.SwitchStmt
	//     *syntax.CaseClause
	//     *syntax.CommClause
	//     *syntax.ForStmt
	//
	Scopes map[syntax.Node]*Scope

	// InitOrder is the list of package-level initializers in the order in which
	// they must be executed. Initializers referring to variables related by an
	// initialization dependency appear in topological order, the others appear
	// in source order. Variables without an initialization expression do not
	// appear in this list.
	InitOrder []*Initializer

	// FileVersions maps a file to its Go version string.
	// If the file doesn't specify a version, the reported
	// string is Config.GoVersion.
	// Version strings begin with “go”, like “go1.21”, and
	// are suitable for use with the [go/version] package.
	FileVersions map[*syntax.PosBase]string

	LogosChecks        map[syntax.Expr]LogosCheck      // logos M3-S5 hook: MustNonNil sites for platform-pointer stores.
	LogosAddrFresh     map[syntax.Expr]bool            // logos M6-S2 hook: `&expr` operations lowering to new(expr).
	LogosFieldDefaults map[*Struct][]LogosFieldDefault // logos M6-S3 hook: struct field defaults.
	LogosStaticJSON    map[*Named]bool

	LogosGroupTerminating  map[*syntax.GroupStmt]bool  // logos hook: `go group` statements whose block ends in a terminating statement, so the lowering emits no join after it.
	LogosGroupNested       map[*syntax.GroupStmt]bool  // logos hook: `go group` statements nested inside another group body, submitted as children, never terminating the enclosing body.
	LogosUnionTerminating  map[*syntax.SwitchStmt]bool // Switches that require a synthesized default to prove a result body terminates.
	logosExhaustiveUnion   map[*syntax.SwitchStmt]bool
	logosUnionOperandTypes map[syntax.Pos]Type
	LogosPanicCalls        map[*syntax.CallExpr]bool // Checked calls to the predeclared panic.

	LogosConstSlices map[syntax.Expr]bool  // logos M5-S1 hook: slice expressions over const views with non-constant bounds, for the lowering-time runtime check.
	LogosPropDecls   []*LogosPropDecl      // logos M4-S2 hook: asserted property interfaces per declaring struct.
	LogosCTFE        map[*Const]ctfe.Value // logos M5-S2 hook: evaluated const values (scalars and composites) for lowering.
	LogosUnionTypes  map[string]*Interface
	LogosSpreads     map[*syntax.CompositeLit][]LogosSpread // logos M6-S4 hook: checked `..src` spreads per struct literal.

	LogosConstIfDead           map[syntax.Stmt]bool // logos M7-S1 hook: statements of dead `const if` branches, for comptime checks.
	LogosConstIf               map[*syntax.ConstIfStmt]bool
	LogosTagGet                map[*syntax.CallExpr]LogosTagGet
	LogosCtInst                map[string]*LogosCtInst
	LogosCtPrepared            map[*Func]*LogosCtInst
	LogosCtEjectParams         map[*syntax.FuncDecl][]*syntax.Field
	LogosCtEjectArgs           map[*syntax.Name][]Type
	LogosCtBuiltinTypes        map[syntax.Expr]Type
	LogosCtImports             []string
	LogosCtSilentError         map[*syntax.CallExpr]bool // logos M7-S3 hook: comptime.Error calls an instance check silenced after a terminating const switch, for lowering to erase.
	LogosCtFinish              func(*Package, *Info, *Config)
	LogosCtGenerics            map[*Func]LogosCtGeneric
	LogosCtImport              func(*Func) (LogosCtGeneric, bool)
	LogosCtGraph               map[string][]string     // semantic instance ID to forwarding targets in checked edge order
	LogosCtSiteKeys            map[*syntax.Name]string // exact semantic instance requested at a checked use
	LogosCtDirectCalls         map[*syntax.Name]bool   // selectors that directly call a comptime generic method; exempt from method-value rejection
	LogosCtInitWitnesses       map[*Var][]*Var
	LogosCtExportNamedDefaults LogosCtNamedDefaults
	LogosCtImportNamedDefaults func(*Named) LogosCtNamedTypeDefaults
	LogosCtExportConstMaps     map[string]LogosCtConstMapExport
	LogosCtImportConstMap      func(path, name string) (LogosCtConstMap, bool)
	LogosCtConstMapUses        map[*syntax.Name]LogosCtConstMapRef
	LogosCtGlobalRefs          map[Object]bool
	LogosCtDefaultOrigin       *Info
	LogosCtProperties          map[*syntax.SelectorExpr]LogosCtProperty
	LogosYieldForms            map[syntax.Stmt]*syntax.YieldStmt
	LogosConstSel              map[*syntax.SelectorExpr]LogosConstCaseRef      // logos M7-S4 hook: interface-case selectors on the switched value, by their case and element.
	LogosConstConv             map[syntax.Expr]LogosConstCaseRef               // logos M7-S4 hook: interface-case operands of the switched type boxed to the case interface, by their case and element.
	LogosConstCases            map[LogosConstCaseKey]LogosConstCase            // logos M7-S4 hook: the case-scope substitution of each `const switch` case and element.
	LogosConstSwitchScope      map[*syntax.ConstSwitchStmt]LogosConstSwitchCtx // logos M7-S4 hook: the scope, signature, tag and version enclosing each `const switch`, for lowering-time checks.
	LogosConstFor              map[syntax.Node]*LogosConstFor                  // logos M7-S2 hook: checked `const for` statements for unrolling.
	LogosDisqual               map[*syntax.BlockStmt][]LogosNarrowFrame        // logos M7-S2 hook: narrowing-disqualified names per function body, for copy checks.
	LogosImporter              Importer                                        // logos M7-S3 hook: the importer of the check, for comptime copies that name packages the checked files do not import.
	LogosContext               *Context                                        // logos M7-S3 hook: the canonical context of the check, for comptime copies to share instance identity.
	LogosCTFEMaxSteps          int                                             // logos M5-S2 hook: step limit for CTFE and copy checkers.
	logosIterationEntry        *logosIterationEntry

	LogosPlatformRets     map[syntax.Pos][]LogosPlatformRet // logos M9-S2 hook: start positions of return operands holding platform pointers that convert to an interface result.
	LogosPlatformRetSlots map[*syntax.ReturnStmt]map[int]LogosPlatformRet

	LogosConstCov map[syntax.Expr]Type // original const-slice arguments mapped to target interface elements

	LogosZeroLit map[syntax.Expr]bool // logos hook: empty composite literals admitted as the zero value (T{}, int{}), for lowering to respell as *new(T)

	// LogosConstFuncs carries the first check's CTFE proof for
	// same-package functions, keyed by package path and object name
	// (path+"\x00"+object, SPEC Sec 2.1, T-201), so an instance checked
	// for its defining package never reads a function of the
	// instantiating package (SPEC Sec 2.5, T-205). Each entry records
	// the checked body for transitive evaluation plus whether the first
	// check saw it through a `const func` declaration. Copy checkers
	// run on fresh checkers sharing this Info, so they read the proof
	// from Info instead of a package-level global; the first check's
	// static purity scan remains the impurity verdict. The first record
	// wins, so a later observation through a plain declaration cannot
	// downgrade it.
	LogosConstFuncs map[string]LogosConstFunc
}

// LogosTagGet records a checked const-for field lookup. A nil Value
// means that the key must still be evaluated at run time.
type LogosTagGet struct {
	Receiver syntax.Expr
	Tag      string
	Value    constant.Value
}

// LogosCtInst holds one concrete check of a comptime generic. Its Info is
// keyed by the declaration nodes and is separate from declaration-time Info.
type LogosCtInst struct {
	Origin   *Func
	Targs    []Type
	ABITargs []Type
	ID       string
	Decl     *syntax.FuncDecl
	Helpers  []syntax.Decl
	Readonly []*Var
	Sig      *Signature
	Sym      string
	Pkg      *Package
	Info     *Info
}

// LogosCtGeneric records either a deferred comptime body and its lexical
// scope, or the checked generic uses in an ordinary generic body.
type LogosCtGeneric struct {
	Decl      *syntax.FuncDecl
	Scope     *Scope
	GoVersion string
	Edges     []LogosCtEdge
}

// LogosCtNamedDefault names a field and its defining-package factory.
type LogosCtNamedDefault struct {
	Field       string
	Factory     *Func
	FactoryName string
}

// LogosCtNamedTypeDefaults records either direct defaults or a derived type's
// declaration RHS, using the type's own binders.
type LogosCtNamedTypeDefaults struct {
	Fields []LogosCtNamedDefault
	RHS    Type
}

// LogosCtNamedDefaults is the defining package's export snapshot, keyed by
// the declarations' lexical names.
type LogosCtNamedDefaults map[string]LogosCtNamedTypeDefaults

// LogosCtConstMap describes the single owning package's native const map.
// Binding is the lexical semantic object, not a runtime global reference.
type LogosCtConstMap struct {
	Type        Type
	Binding     *Var
	Count       int
	Bearing     bool
	Lookup      *Func
	Materialize *Func
	Iterate     *Func
}

type LogosCtConstMapRole uint8

const (
	LogosCtMapLookup LogosCtConstMapRole = iota
	LogosCtMapMaterialize
	LogosCtMapIterate
)

// LogosCtConstMapRef binds one generated native identifier to an operation on
// the original const declaration. It remains valid across checker instances.
type LogosCtConstMapRef struct {
	Path string
	Name string
	Role LogosCtConstMapRole
}

// Helper picks the checked native function for this operation.
func (row LogosCtConstMap) Helper(role LogosCtConstMapRole) *Func {
	switch role {
	case LogosCtMapLookup:
		return row.Lookup
	case LogosCtMapMaterialize:
		return row.Materialize
	case LogosCtMapIterate:
		return row.Iterate
	}
	return nil
}

// LogosCtConstMapExport records the owner-generated declaration names before
// the plain Go recheck binds them to exact package objects.
type LogosCtConstMapExport struct {
	Type        Type
	Count       int
	Bearing     bool
	Lookup      string
	Materialize string
	Iterate     string
}

// LogosCtProperty preserves a constraint's property dispatch at a checked
// selector. Getter and Setter bind the accessor selected by the constraint.
type LogosCtProperty struct {
	Prop   LogosProp
	Getter *Func
	Setter *Func
}

// LogosCtEdge records one generic use, including inferred instantiations
// and function values. Its arguments may reference the enclosing binders.
type LogosCtEdge struct {
	Origin *Func
	Targs  []Type
	Pos    syntax.Pos
	Site   *syntax.Name
	info   *Info
}

// LogosCtTypeAndValue converts isolated checker facts for a concrete syntax node.
func LogosCtTypeAndValue(tv TypeAndValue) syntax.TypeAndValue {
	stv := syntax.TypeAndValue{Type: tv.Type, Value: tv.Value}
	if tv.IsVoid() {
		stv.SetIsVoid()
	}
	if tv.IsType() {
		stv.SetIsType()
	}
	if tv.IsBuiltin() {
		stv.SetIsBuiltin()
	}
	if tv.IsValue() {
		stv.SetIsValue()
	}
	if tv.IsNil() {
		stv.SetIsNil()
	}
	if tv.Addressable() {
		stv.SetAddressable()
	}
	if tv.Assignable() {
		stv.SetAssignable()
	}
	if tv.HasOk() {
		stv.SetHasOk()
	}
	return stv
}

// LogosComptimePackage returns the shared package for the compiler's
// comptime pseudo-import.
func LogosComptimePackage() *Package {
	return logosComptimePackage()
}

func (info *Info) recordTypes() bool {
	return info.Types != nil || info.StoreTypesInSyntax
}

// TypeOf returns the type of expression e, or nil if not found.
// Precondition 1: the Types map is populated or StoreTypesInSyntax is set.
// Precondition 2: Uses and Defs maps are populated.
func (info *Info) TypeOf(e syntax.Expr) Type {
	if info.Types != nil {
		if t, ok := info.Types[e]; ok {
			return t.Type
		}
	} else if info.StoreTypesInSyntax {
		if tv := e.GetTypeInfo(); tv.Type != nil {
			return tv.Type
		}
	}

	if id, _ := e.(*syntax.Name); id != nil {
		if obj := info.ObjectOf(id); obj != nil {
			return obj.Type()
		}
	}
	return nil
}

// ObjectOf returns the object denoted by the specified id,
// or nil if not found.
//
// If id is an embedded struct field, ObjectOf returns the field (*Var)
// it defines, not the type (*TypeName) it uses.
//
// Precondition: the Uses and Defs maps are populated.
func (info *Info) ObjectOf(id *syntax.Name) Object {
	if obj := info.Defs[id]; obj != nil {
		return obj
	}
	return info.Uses[id]
}

// PkgNameOf returns the local package name defined by the import,
// or nil if not found.
//
// For dot-imports, the package name is ".".
//
// Precondition: the Defs and Implicts maps are populated.
func (info *Info) PkgNameOf(imp *syntax.ImportDecl) *PkgName {
	var obj Object
	if imp.LocalPkgName != nil {
		obj = info.Defs[imp.LocalPkgName]
	} else {
		obj = info.Implicits[imp]
	}
	pkgname, _ := obj.(*PkgName)
	return pkgname
}

// TypeAndValue reports the type and value (for constants)
// of the corresponding expression.
type TypeAndValue struct {
	mode  operandMode
	Type  Type
	Value constant.Value
}

// IsVoid reports whether the corresponding expression
// is a function call without results.
func (tv TypeAndValue) IsVoid() bool {
	return tv.mode == novalue
}

// IsType reports whether the corresponding expression specifies a type.
func (tv TypeAndValue) IsType() bool {
	return tv.mode == typexpr
}

// IsBuiltin reports whether the corresponding expression denotes
// a (possibly parenthesized) built-in function.
func (tv TypeAndValue) IsBuiltin() bool {
	return tv.mode == builtin
}

// IsValue reports whether the corresponding expression is a value.
// Builtins are not considered values. Constant values have a non-
// nil Value.
func (tv TypeAndValue) IsValue() bool {
	switch tv.mode {
	case constant_, variable, mapindex, value, nilvalue, commaok, commaerr:
		return true
	}
	return false
}

// IsNil reports whether the corresponding expression denotes the
// predeclared value nil. Depending on context, it may have been
// given a type different from UntypedNil.
func (tv TypeAndValue) IsNil() bool {
	return tv.mode == nilvalue
}

// Addressable reports whether the corresponding expression
// is addressable (https://golang.org/ref/spec#Address_operators).
func (tv TypeAndValue) Addressable() bool {
	return tv.mode == variable
}

// Assignable reports whether the corresponding expression
// is assignable to (provided a value of the right type).
func (tv TypeAndValue) Assignable() bool {
	return tv.mode == variable || tv.mode == mapindex
}

// HasOk reports whether the corresponding expression may be
// used on the rhs of a comma-ok assignment.
func (tv TypeAndValue) HasOk() bool {
	return tv.mode == commaok || tv.mode == mapindex
}

// Instance reports the type arguments and instantiated type for type and
// function instantiations. For type instantiations, Type will be of dynamic
// type *Named. For function instantiations, Type will be of dynamic type
// *Signature.
type Instance struct {
	TypeArgs *TypeList
	Type     Type
}

func (inst Instance) String() string {
	return fmt.Sprintf("%s%s", inst.TypeArgs, inst.Type)
}

// An Initializer describes a package-level variable, or a list of variables in case
// of a multi-valued initialization expression, and the corresponding initialization
// expression.
type Initializer struct {
	Lhs []*Var // var Lhs = Rhs
	Rhs syntax.Expr
}

func (init *Initializer) String() string {
	var buf strings.Builder
	for i, lhs := range init.Lhs {
		if i > 0 {
			buf.WriteString(", ")
		}
		buf.WriteString(lhs.Name())
	}
	buf.WriteString(" = ")
	syntax.Fprint(&buf, init.Rhs, syntax.ShortForm)
	return buf.String()
}

// Check type-checks a package and returns the resulting package object and
// the first error if any. Additionally, if info != nil, Check populates each
// of the non-nil maps in the Info struct.
//
// The package is marked as complete if no errors occurred, otherwise it is
// incomplete. See Config.Error for controlling behavior in the presence of
// errors.
//
// The package is specified by a list of *syntax.Files and corresponding
// file set, and the package path the package is identified with.
// The clean path must not be empty or dot (".").
func (conf *Config) Check(path string, files []*syntax.File, info *Info) (*Package, error) {
	pkg := NewPackage(path, "")
	return pkg, NewChecker(conf, pkg, info).Files(files)
}

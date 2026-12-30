// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2

import (
	"cmd/compile/internal/syntax"
	"errors"
	"go/constant"
	"strings"
	"testing"
)

func TestComptimeMetaIntrinsics(t *testing.T) {
	const src = `package sample

import "comptime"

type User struct {
	ID   int
	Name string
}

func (User) ValueTag() string  { return "ok" }
func (*User) PtrTag() string   { return "ptr" }

type ValueTagger interface {
	ValueTag() string
}

type PtrTagger interface {
	PtrTag() string
}

type OtherTagger interface {
	ValueTag() string
}

type TaggedA struct {
	ID int ` + "`json:\"id\"`" + `
}

type TaggedB struct {
	ID int ` + "`json:\"user_id\"`" + `
}

type MyByte uint8
type MyBytes []MyByte
type NamedBiChan chan int
type NamedRecvChan <-chan int

type NonComp struct {
	Items []string
}

type One struct {
	ID int
}

type Box[T any] struct {
	Val T
}

type SelfRefNodes [comptime.NumField[struct{ Next *SelfRefNodes }]()]int

const (
	userName      = comptime.TypeName[User]()
	userString    = comptime.TypeString[User]()
	userPkg       = comptime.PkgPath[User]()
	userKind      = comptime.KindString[User]()
	ptrKind       = comptime.KindString[*User]()
	byteKind      = comptime.KindString[byte]()
	runeKind      = comptime.KindString[rune]()
	chanKind      = comptime.KindString[<-chan int]()
	funcKind      = comptime.KindString[func(int) error]()
	optKind       = comptime.KindString[int?]()
	bareOptKind   = comptime.KindString[*User?]()
	bitsI8        = comptime.Bits[int8]()
	bitsU32       = comptime.Bits[uint32]()
	bitsF64       = comptime.Bits[float64]()
	bitsC128      = comptime.Bits[complex128]()
	bitsInt       = comptime.Bits[int]()
	implVal       = comptime.Implements[User, ValueTagger]()
	implPtrOnVal  = comptime.Implements[User, PtrTagger]()
	implPtrOnPtr  = comptime.Implements[*User, PtrTagger]()
	implValOnPtr  = comptime.Implements[*User, ValueTagger]()
	implIface     = comptime.Implements[ValueTagger, OtherTagger]()
	assignChanOk  = comptime.AssignableTo[NamedBiChan, <-chan int]()
	assignChanBad = comptime.AssignableTo[NamedBiChan, NamedRecvChan]()
	assignTagBad  = comptime.AssignableTo[TaggedA, struct{ ID int }]()
	convTagOk     = comptime.ConvertibleTo[TaggedA, TaggedB]()
	convPtrTagOk  = comptime.ConvertibleTo[*TaggedA, *TaggedB]()
	convIfacePtr  = comptime.ConvertibleTo[*ValueTagger, *OtherTagger]()
	convSameIPtr  = comptime.ConvertibleTo[*ValueTagger, *ValueTagger]()
	convStrBytes  = comptime.ConvertibleTo[string, MyBytes]()
	convSliceArr  = comptime.ConvertibleTo[[]int, [2]int]()
	convSliceAPtr = comptime.ConvertibleTo[[]int, *[2]int]()
	convFloatStr  = comptime.ConvertibleTo[float64, string]()
	userComp      = comptime.Comparable[User]()
	nonComp       = comptime.Comparable[NonComp]()
	userFields    = comptime.NumField[User]()
	optPkg        = comptime.PkgPath[int?]()
	optString     = comptime.TypeString[int?]()
	optName       = comptime.TypeName[int?]()
	boxOptStr     = comptime.TypeString[Box[int?]]()
	boxOptName    = comptime.TypeName[Box[int?]]()
	selfRefLen    = len(SelfRefNodes{})
)

func perField[T any]() int {
	return 100 / comptime.NumField[T]()
}

func perFieldMinusOne[T any]() int {
	return 100 / (comptime.NumField[T]() - 1)
}

func fieldArrayAndCond[T any]() int {
	var scratch [comptime.NumField[T]()]int
	const nf = comptime.NumField[T]()
	const if nf >= 0 {
		return len(scratch) + 100/max(0, comptime.NumField[T]()+1)
	} else {
		return "unreachable"
	}
}

func firstFieldSlot[T any]() int {
	var a [comptime.NumField[T]()]int
	a[0] = comptime.Len[[comptime.NumField[T]()]int]()
	return a[0]
}

func nameLenDiv[T any]() int {
	return 100 / len(comptime.TypeName[T]())
}

func elemFieldCount[T any]() int {
	type E comptime.Elem[T]
	return comptime.NumField[E]()
}

func dependentKeyLiteral[T any]() int {
	a := [4]int{3: 10, comptime.Len[[comptime.NumField[T]()]int](): 20, 30}
	return a[1] + a[2] + a[3]
}

func ratio[T any]() int {
	return 100 / (comptime.SizeOf[[comptime.NumField[T]()]byte]() - 1)
}

func genericRelAndBits[T any]() int {
	score := 0
	const if comptime.Implements[T, ValueTagger]() {
		score += 1
	}
	const if comptime.ConvertibleTo[T, string]() {
		score += 10
	}
	const if comptime.IsBasic[T]() {
		score += 100
	}
	const if comptime.IsChan[T]() {
		score += 1000
	}
	const if comptime.IsFunc[T]() {
		score += 10000
	}
	return score
}

func genericBits[T ~int32 | ~float64]() int {
	var buf [comptime.Bits[T]()]byte
	return len(buf)
}

func checkPreds() int {
	n := perField[User]() + perFieldMinusOne[User]() + fieldArrayAndCond[User]() +
		firstFieldSlot[User]() + nameLenDiv[User]() + elemFieldCount[[1]User]() +
		dependentKeyLiteral[One]() + ratio[User]() +
		genericRelAndBits[User]() + genericRelAndBits[int32]() +
		genericRelAndBits[chan int]() + genericRelAndBits[func()]() +
		genericBits[int32]() + genericBits[float64]()
	const if comptime.IsPointer[*User]() {
		n += 1
	}
	const if comptime.IsSlice[[]User]() {
		n += 10
	}
	const if comptime.IsMap[map[string]User]() {
		n += 100
	}
	const if comptime.IsChan[chan User]() {
		n += 1000
	}
	const if comptime.IsFunc[func(User)]() {
		n += 10000
	}
	const if comptime.IsBasic[string]() && !comptime.IsBasic[User]() {
		n += 100000
	}
	return n
}
`
	f, err := syntax.Parse(syntax.NewFileBase("meta.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	info := &Info{
		Types:      make(map[syntax.Expr]TypeAndValue),
		Defs:       make(map[*syntax.Name]Object),
		Uses:       make(map[*syntax.Name]Object),
		Selections: make(map[*syntax.SelectorExpr]*Selection),
		Implicits:  make(map[syntax.Node]Object),
		Scopes:     make(map[syntax.Node]*Scope),
		Instances:  make(map[*syntax.Name]Instance),
	}
	conf := Config{Logos: true}
	pkg, err := conf.Check("example.com/app/sample", []*syntax.File{f}, info)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	wantConsts := map[string]string{
		"userName":      `"User"`,
		"userString":    `"sample.User"`,
		"userPkg":       `"example.com/app/sample"`,
		"userKind":      `"struct"`,
		"ptrKind":       `"ptr"`,
		"byteKind":      `"uint8"`,
		"runeKind":      `"int32"`,
		"chanKind":      `"chan"`,
		"funcKind":      `"func"`,
		"optKind":       `"struct"`,
		"bareOptKind":   `"ptr"`,
		"bitsI8":        "8",
		"bitsU32":       "32",
		"bitsF64":       "64",
		"bitsC128":      "128",
		"bitsInt":       "64",
		"implVal":       "true",
		"implPtrOnVal":  "false",
		"implPtrOnPtr":  "true",
		"implValOnPtr":  "true",
		"implIface":     "true",
		"assignChanOk":  "true",
		"assignChanBad": "false",
		"assignTagBad":  "false",
		"convTagOk":     "true",
		"convPtrTagOk":  "true",
		"convIfacePtr":  "false",
		"convSameIPtr":  "true",
		"convStrBytes":  "true",
		"convSliceArr":  "true",
		"convSliceAPtr": "true",
		"convFloatStr":  "false",
		"userComp":      "true",
		"nonComp":       "false",
		"userFields":    "2",
		"optPkg":        `"logos/rt"`,
		"optString":     `"rt.Option[int]"`,
		"optName":       `"Option[int]"`,
		"boxOptStr":     `"sample.Box[logos/rt.Option[int]]"`,
		"boxOptName":    `"Box[logos/rt.Option[int]]"`,
		"selfRefLen":    "1",
	}
	for name, want := range wantConsts {
		obj, ok := pkg.Scope().Lookup(name).(*Const)
		if !ok || obj == nil {
			t.Fatalf("missing const %s", name)
		}
		got := obj.Val().ExactString()
		if obj.Val().Kind() == constant.Bool {
			if constant.BoolVal(obj.Val()) {
				got = "true"
			} else {
				got = "false"
			}
		}
		if got != want {
			t.Errorf("const %s = %s, want %s", name, got, want)
		}
	}

	// Verify LogosComptimeMetaValid rejects unexported fields in generic type args,
	// non-numeric Bits targets, and non-interface Implements targets.
	unexpField := NewField(nopos, pkg, "x", Typ[Int], false)
	anonSt := NewStruct([]*Var{unexpField}, nil)
	boxObj := pkg.Scope().Lookup("Box").(*TypeName)
	boxUnexp, err := Instantiate(nil, boxObj.Type(), []Type{anonSt}, false)
	if err != nil {
		t.Fatalf("instantiate Box: %v", err)
	}
	if LogosComptimeMetaValid("TypeString", boxUnexp) || LogosComptimeMetaValid("TypeName", boxUnexp) {
		t.Fatal("expected Box[struct{ x int }] to be rejected by LogosComptimeMetaValid for TypeString/TypeName")
	}
	if !LogosComptimeMetaValid("PkgPath", boxUnexp) || !LogosComptimeMetaValid("NumField", boxUnexp) || !LogosComptimeMetaValid("KindString", boxUnexp) {
		t.Fatal("expected Box[struct{ x int }] to remain valid for PkgPath, NumField, and KindString")
	}
	if LogosComptimeMetaValid("Bits", Typ[String]) || !LogosComptimeMetaValid("Bits", Typ[Float64]) {
		t.Fatal("unexpected LogosComptimeMetaValid result for Bits")
	}
	anyTP := NewTypeParam(NewTypeName(nopos, pkg, "AnyTP", nil), universeAny.Type())
	if LogosComptimeMetaValid("Bits", anyTP) {
		t.Fatal("expected unconstrained type param to be rejected for Bits")
	}
	if LogosComptimeMetaValid2("Implements", Typ[Int], anyTP) {
		t.Fatal("expected unconstrained second type param to be rejected for Implements")
	}
	valTagger := pkg.Scope().Lookup("ValueTagger").Type()
	if !LogosComptimeMetaValid2("Implements", anyTP, valTagger) {
		t.Fatal("expected Implements[T, ValueTagger] to be valid for unconstrained T")
	}

	// Verify [comptime::not_numeric] and [comptime::not_interface] diagnostics.
	for _, tc := range []struct {
		name string
		code string
		want string
	}{
		{
			name: "bits_non_numeric",
			code: `package bad; import "comptime"; const x = comptime.Bits[string]()`,
			want: "[comptime::not_numeric]",
		},
		{
			name: "implements_non_iface",
			code: `package bad; import "comptime"; const x = comptime.Implements[int, string]()`,
			want: "[comptime::not_interface]",
		},
		{
			name: "pred_outside_const_if",
			code: `package bad; import "comptime"; var x = comptime.IsChan[chan int]()`,
			want: "[comptime::runtime_use]",
		},
	} {
		tf, err := syntax.Parse(syntax.NewFileBase(tc.name+".lgo"), strings.NewReader(tc.code), nil, nil, syntax.LogosMode)
		if err != nil {
			t.Fatalf("parse %s: %v", tc.name, err)
		}
		if _, err := conf.Check("example.com/app/"+tc.name, []*syntax.File{tf}, nil); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: expected error containing %s, got %v", tc.name, tc.want, err)
		}
	}

	// Verify shared visited-set traversal stays linear on deep repeated struct DAGs.
	cur := Type(Typ[Int])
	for i := range 40 {
		ptr := NewPointer(cur)
		st := NewStruct([]*Var{
			NewField(nopos, pkg, "L", ptr, false),
			NewField(nopos, pkg, "R", ptr, false),
		}, nil)
		nm := NewTypeName(nopos, pkg, "DagNode"+string(rune('A'+i%26)), nil)
		cur = NewNamed(nm, st, nil)
	}
	if logosHasUnknownType(cur) {
		t.Fatal("expected concrete 40-level diamond struct DAG to have no unknown types")
	}
	if !LogosComptimeMetaValid("TypeName", cur) {
		t.Fatal("expected concrete 40-level diamond struct DAG TypeName to be valid")
	}
	// Verify deferred array bounds still reject out-of-bounds indexing when
	// specialized on an empty struct.
	const badSrc = `package bad
import "comptime"
type One struct { ID int }
func first[T any]() int {
	var a [comptime.NumField[T]()]int
	return a[0]
}
func ratio[T any]() int {
	return 100 / (comptime.SizeOf[[comptime.NumField[T]()]byte]() - 1)
}
func badCall() int { return first[struct{}]() }
func badRatio() int { return ratio[One]() }
`
	bf, err := syntax.Parse(syntax.NewFileBase("bad.lgo"), strings.NewReader(badSrc), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse bad: %v", err)
	}
	if _, err := conf.Check("example.com/app/bad", []*syntax.File{bf}, nil); err == nil || !strings.Contains(err.Error(), "out of bounds") {
		t.Fatalf("expected specialization first[struct{}]() to fail bounds check, got %v", err)
	}

	const zeroSrc = `package zero
import "comptime"
type One struct { ID int }
func ratio[T any]() int {
	return 100 / (comptime.SizeOf[[comptime.NumField[T]()]byte]() - 1)
}
func badRatio() int { return ratio[One]() }
`
	zf, err := syntax.Parse(syntax.NewFileBase("zero.lgo"), strings.NewReader(zeroSrc), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse zero: %v", err)
	}
	if _, err := conf.Check("example.com/app/zero", []*syntax.File{zf}, nil); err == nil || !strings.Contains(err.Error(), "division by zero") {
		t.Fatalf("expected specialization ratio[One]() to reject a zero divisor, got %v", err)
	}
}

func TestComptimeRelationalUnnamedIfaceAndScopedNamed(t *testing.T) {
	const src = `package rel

import "comptime"

type Box[T any] struct{ V T }

type HandlerImpl struct{}

func (HandlerImpl) Handle(interface{ M() string }) {}

type NamedI1 interface{ M() string }
type NamedI2 interface{ M() string }

type ScopedT int
type PkgScopedAlias = ScopedT

const (
	assignUnnamedIfaceSlice = comptime.AssignableTo[[]interface{ M() string }, []interface{ M() string }]()
	convUnnamedIfaceSlice   = comptime.ConvertibleTo[[]interface{ M() string }, []interface{ M() string }]()
	implUnnamedIfaceParam   = comptime.Implements[HandlerImpl, interface{ Handle(interface{ M() string }) }]()
	convNamedIfaceSlice     = comptime.ConvertibleTo[[]NamedI1, []NamedI2]()
)

func checkScopedConv[U any]() {
	const if !comptime.ConvertibleTo[[]PkgScopedAlias, []U]() {
		comptime.Error("expected same-named local type slice to be reflect-convertible")
	}
	const if comptime.AssignableTo[[]PkgScopedAlias, []U]() {
		comptime.Error("expected distinct local type slice not to be reflect-assignable")
	}
}

func checkDistinctNameConv[U any]() {
	const if comptime.ConvertibleTo[[]PkgScopedAlias, []U]() {
		comptime.Error("expected differently named local type slice not to be reflect-convertible")
	}
}

func exerciseScoped() {
	type ScopedT int
	type OtherT int
	checkScopedConv[ScopedT]()
	checkDistinctNameConv[OtherT]()

	{
		type LocalT int
		type Holder1 = []LocalT
		type Gen1 = []Box[LocalT]
		{
			type LocalT int
			const if !comptime.ConvertibleTo[Holder1, []LocalT]() {
				comptime.Error("expected []LocalT·1 -> []LocalT·2 to be reflect-convertible")
			}
			const if comptime.AssignableTo[Holder1, []LocalT]() {
				comptime.Error("expected []LocalT·1 -> []LocalT·2 not to be reflect-assignable")
			}
			const if comptime.ConvertibleTo[Gen1, []Box[LocalT]]() {
				comptime.Error("expected []Box[LocalT·1] -> []Box[LocalT·2] not to be reflect-convertible")
			}
		}
	}
}
`
	f, err := syntax.Parse(syntax.NewFileBase("rel.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	conf := Config{Logos: true}
	pkg, err := conf.Check("example.com/app/rel", []*syntax.File{f}, nil)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	for name, want := range map[string]bool{
		"assignUnnamedIfaceSlice": true,
		"convUnnamedIfaceSlice":   true,
		"implUnnamedIfaceParam":   true,
		"convNamedIfaceSlice":     false,
	} {
		obj, ok := pkg.Scope().Lookup(name).(*Const)
		if !ok || obj == nil {
			t.Fatalf("missing const %s", name)
		}
		if got := constant.BoolVal(obj.Val()); got != want {
			t.Errorf("const %s = %v, want %v", name, got, want)
		}
	}
}

type rtMapImporter map[string]*Package

func (m rtMapImporter) Import(path string) (*Package, error) {
	if pkg, ok := m[path]; ok {
		return pkg, nil
	}
	return nil, errors.New("import not found: " + path)
}

func TestComptimeRelationalBoxedOptionVsRTOption(t *testing.T) {
	const rtSrc = `package rt

type Option[T any] struct {
	Value   T
	Present bool
}
`
	var perrs []error
	rtFile, err := syntax.Parse(syntax.NewFileBase("rt.go"), strings.NewReader(rtSrc), func(e error) {
		perrs = append(perrs, e)
	}, nil, 0)
	if err != nil || len(perrs) > 0 {
		t.Fatalf("parse rt.go: %v %v", err, perrs)
	}
	rtPkg, err := (&Config{}).Check("logos/rt", []*syntax.File{rtFile}, nil)
	if err != nil {
		t.Fatalf("check logos/rt: %v", err)
	}

	const src = `package p

import (
	"comptime"
	"logos/rt"
)

type Box[T any] struct{ V T }

const (
	assignDirect    = comptime.AssignableTo[int?, rt.Option[int]]()
	assignReverse   = comptime.AssignableTo[rt.Option[int], int?]()
	convDirect      = comptime.ConvertibleTo[int?, rt.Option[int]]()
	assignSlice     = comptime.AssignableTo[[](int?), []rt.Option[int]]()
	convSlice       = comptime.ConvertibleTo[[](int?), []rt.Option[int]]()
	assignOptSlice  = comptime.AssignableTo[[]int?, rt.Option[[]int]]()
	assignGeneric   = comptime.AssignableTo[Box[int?], Box[rt.Option[int]]]()
	assignNested    = comptime.AssignableTo[(int?)?, rt.Option[rt.Option[int]]]()
	bareMismatch    = !comptime.AssignableTo[(*int)?, rt.Option[*int]]()
	elemMismatch    = !comptime.AssignableTo[int?, rt.Option[int64]]()
)

var _ [1]int = [1]int{}
`
	file, err := syntax.Parse(syntax.NewFileBase("p.lgo"), strings.NewReader(src), func(e error) {
		perrs = append(perrs, e)
	}, nil, syntax.LogosMode)
	if err != nil || len(perrs) > 0 {
		t.Fatalf("parse p.lgo: %v %v", err, perrs)
	}
	conf := &Config{
		Logos:       true,
		LogosUnions: true,
		Importer:    rtMapImporter{"logos/rt": rtPkg},
	}
	pkg, err := conf.Check("p", []*syntax.File{file}, nil)
	if err != nil {
		t.Fatalf("check p.lgo: %v", err)
	}
	for _, name := range []string{
		"assignDirect", "assignReverse", "convDirect",
		"assignSlice", "convSlice", "assignOptSlice", "assignGeneric",
		"assignNested", "bareMismatch", "elemMismatch",
	} {
		c, ok := pkg.Scope().Lookup(name).(*Const)
		if !ok || c == nil || !constant.BoolVal(c.Val()) {
			t.Fatalf("%s = %v, want true", name, c)
		}
	}
}

func TestComptimeRelationalExcludesComptimeMethodTemplates(t *testing.T) {
	const foreignSrc = `package foreign

import "comptime"

type CtBox[T any] struct{ V T }

func (CtBox[T]) Count() int { return comptime.NumField[T]() }

type PlainBox[T any] struct{ V T }

func (PlainBox[T]) Count() int { return 1 }
`
	fForeign, err := syntax.Parse(syntax.NewFileBase("foreign.lgo"), strings.NewReader(foreignSrc), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse foreign.lgo: %v", err)
	}
	foreignInfo := &Info{
		Defs:   make(map[*syntax.Name]Object),
		Uses:   make(map[*syntax.Name]Object),
		Scopes: make(map[syntax.Node]*Scope),
	}
	foreignPkg, err := (&Config{Logos: true}).Check("example.com/foreign", []*syntax.File{fForeign}, foreignInfo)
	if err != nil {
		t.Fatalf("check foreign.lgo: %v", err)
	}
	var foreignCtOrigin *Func
	var foreignCtDecl *syntax.FuncDecl
	for _, decl := range fForeign.DeclList {
		fn, ok := decl.(*syntax.FuncDecl)
		if ok && fn.Recv != nil && fn.Name.Value == "Count" {
			if obj, ok := foreignInfo.Defs[fn.Name].(*Func); ok && LogosUsesComptime(fn, foreignInfo.Scopes[fForeign]) {
				foreignCtOrigin = obj
				foreignCtDecl = fn
			}
		}
	}
	if foreignCtOrigin == nil || foreignCtDecl == nil {
		t.Fatal("failed to locate foreign CtBox.Count origin")
	}

	const src = `package p

import (
	"comptime"
	"example.com/foreign"
)

type Counter interface {
	Count() int
}

type LocalCtBox[T any] struct{}

func (LocalCtBox[T]) Count() int {
	return comptime.NumField[T]()
}

type LocalPlainBox[T any] struct{}

func (LocalPlainBox[T]) Count() int {
	return 1
}

type ConcreteCt struct{ A int }

func (ConcreteCt) Count() int {
	return comptime.NumField[ConcreteCt]()
}

const (
	localCtImpl      = comptime.Implements[LocalCtBox[struct{}], Counter]()
	localCtPtrImpl   = comptime.Implements[*LocalCtBox[struct{}], Counter]()
	localCtEmbedImpl = comptime.Implements[struct{ LocalCtBox[struct{}] }, Counter]()
	localCtAssign    = comptime.AssignableTo[LocalCtBox[struct{}], Counter]()
	localCtConv      = comptime.ConvertibleTo[LocalCtBox[struct{}], Counter]()
	foreignCtImpl    = comptime.Implements[foreign.CtBox[struct{}], Counter]()
	foreignCtAssign  = comptime.AssignableTo[foreign.CtBox[struct{}], Counter]()
	foreignCtConv    = comptime.ConvertibleTo[foreign.CtBox[struct{}], Counter]()
	localPlainImpl   = comptime.Implements[LocalPlainBox[struct{}], Counter]()
	foreignPlainImpl = comptime.Implements[foreign.PlainBox[struct{}], Counter]()
	concreteCtImpl   = comptime.Implements[ConcreteCt, Counter]()
)

func verifyInSpecialization[T any]() {
	const if comptime.Implements[LocalCtBox[T], Counter]() {
		comptime.Error("comptime method template should not satisfy Counter in specialization")
	}
	const if comptime.Implements[foreign.CtBox[T], Counter]() {
		comptime.Error("imported comptime method template should not satisfy Counter in specialization")
	}
	const if !comptime.Implements[LocalPlainBox[T], Counter]() {
		comptime.Error("ordinary generic receiver method should satisfy Counter")
	}
}

func run() {
	verifyInSpecialization[struct{ X int }]()
}
`
	f, err := syntax.Parse(syntax.NewFileBase("p.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatalf("parse p.lgo: %v", err)
	}
	info := &Info{
		Types:     make(map[syntax.Expr]TypeAndValue),
		Defs:      make(map[*syntax.Name]Object),
		Uses:      make(map[*syntax.Name]Object),
		Instances: make(map[*syntax.Name]Instance),
		Scopes:    make(map[syntax.Node]*Scope),
	}
	info.LogosCtImport = func(fn *Func) (LogosCtGeneric, bool) {
		if fn.Origin() == foreignCtOrigin {
			return LogosCtGeneric{Decl: foreignCtDecl, Scope: foreignInfo.Scopes[fForeign]}, true
		}
		return LogosCtGeneric{}, false
	}
	conf := &Config{
		Logos:    true,
		Importer: rtMapImporter{"example.com/foreign": foreignPkg},
	}
	pkg, err := conf.Check("p", []*syntax.File{f}, info)
	if err != nil {
		t.Fatalf("check p.lgo: %v", err)
	}
	for name, want := range map[string]bool{
		"localCtImpl":      false,
		"localCtPtrImpl":   false,
		"localCtEmbedImpl": false,
		"localCtAssign":    false,
		"localCtConv":      false,
		"foreignCtImpl":    false,
		"foreignCtAssign":  false,
		"foreignCtConv":    false,
		"localPlainImpl":   true,
		"foreignPlainImpl": true,
		"concreteCtImpl":   true,
	} {
		c, ok := pkg.Scope().Lookup(name).(*Const)
		if !ok || c == nil {
			t.Fatalf("missing const %s", name)
		}
		if got := constant.BoolVal(c.Val()); got != want {
			t.Errorf("const %s = %v, want %v", name, got, want)
		}
	}
}

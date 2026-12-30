// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"internal/testenv"
	"strings"
	"testing"

	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
)

type staticReflectOverlayImporter struct {
	base *lintImporter
	pkgs map[string]*types2.Package
}

func (m *staticReflectOverlayImporter) Import(path string) (*types2.Package, error) {
	return m.ImportFrom(path, "", 0)
}

func (m *staticReflectOverlayImporter) ImportFrom(path, srcDir string, mode types2.ImportMode) (*types2.Package, error) {
	if pkg := m.pkgs[path]; pkg != nil {
		return pkg, nil
	}
	return m.base.ImportFrom(path, srcDir, mode)
}

func checkSrcWithForeign(t *testing.T, name, src string, foreignPkgs map[string]string) *Input {
	t.Helper()
	imp := &staticReflectOverlayImporter{
		base: &lintImporter{pkgs: make(map[string]*types2.Package)},
		pkgs: make(map[string]*types2.Package),
	}
	for importPath, fsrc := range foreignPkgs {
		var perrs []error
		ffile, err := syntax.Parse(syntax.NewFileBase(importPath+".go"), strings.NewReader(fsrc), func(e error) {
			perrs = append(perrs, e)
		}, nil, syntax.CheckBranches)
		if err != nil || len(perrs) > 0 || ffile == nil {
			t.Fatalf("parse %s: %v %v", importPath, err, perrs)
		}
		fpkg, err := (&types2.Config{Importer: imp}).Check(importPath, []*syntax.File{ffile}, nil)
		if err != nil {
			t.Fatalf("check %s: %v", importPath, err)
		}
		imp.pkgs[importPath] = fpkg
	}
	var perrs []error
	file, err := syntax.Parse(syntax.NewFileBase(name), strings.NewReader(src), func(e error) {
		perrs = append(perrs, e)
	}, nil, syntax.CheckBranches|syntax.LogosMode)
	if err != nil || len(perrs) > 0 || file == nil {
		t.Fatalf("parse %s: %v %v", name, err, perrs)
	}
	info := &types2.Info{
		StoreTypesInSyntax: true,
		Defs:               make(map[*syntax.Name]types2.Object),
		Uses:               make(map[*syntax.Name]types2.Object),
		Selections:         make(map[*syntax.SelectorExpr]*types2.Selection),
		Implicits:          make(map[syntax.Node]types2.Object),
		Scopes:             make(map[syntax.Node]*types2.Scope),
		Instances:          make(map[*syntax.Name]types2.Instance),
	}
	var errs []error
	var reported []Reported
	onErr := func(e error) {
		if r, ok := ReportedOf(e); ok {
			reported = append(reported, r)
			return
		}
		errs = append(errs, e)
	}
	conf := &types2.Config{
		Importer:    imp,
		Error:       onErr,
		Logos:       true,
		LogosUnions: true,
	}
	pkg, _ := conf.Check("p", []*syntax.File{file}, info)
	if len(errs) > 0 {
		t.Fatalf("check %s: %v", name, errs)
	}
	return &Input{
		Pkg:         pkg,
		Info:        info,
		Files:       []*syntax.File{file},
		Sources:     map[*syntax.File][]byte{file: []byte(src)},
		Kind:        KindLgo,
		LintCommand: true,
		Reported:    reported,
		Importer:    imp,
	}
}

func TestStaticReflectRuleAndAutofix(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	r, ok := Lookup("perf::static_reflect")
	if !ok || r.Go || !r.LintOnly || r.Group != Perf {
		t.Fatalf("Lookup(perf::static_reflect) = %+v, %v", r, ok)
	}

	t.Run("replaces single reflect import with comptime", func(t *testing.T) {
		const src = `package p

import "reflect"

type Widget struct {
	A int
	B string
}

func name() string {
	return reflect.TypeFor[Widget]().Name()
}
`
		const want = `package p

import "comptime"

type Widget struct {
	A int
	B string
}

func name() string {
	return comptime.TypeName[Widget]()
}
`
		in := checkSrc(t, KindLgo, "widget.lgo", src)
		results := Run(in)
		var got *Result
		for i := range results {
			if results[i].Rule == "perf::static_reflect" {
				got = &results[i]
				break
			}
		}
		if got == nil || len(got.Fixes) != 1 || len(got.Fixes[0].CompanionEdits()) != 1 {
			t.Fatalf("expected perf::static_reflect autofix with companion import edit, got %+v", results)
		}
		rewritten := applyAtomicFix(t, src, got.Pos, got.End, got.Fixes[0])
		if rewritten != want {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, want)
		}
		for _, rr := range Run(checkSrc(t, KindLgo, "widget.lgo", rewritten)) {
			if rr.Rule == "perf::static_reflect" {
				t.Fatalf("rewritten source still triggered perf::static_reflect: %+v", rr)
			}
		}
	})

	t.Run("removes unused reflect import when comptime is already imported", func(t *testing.T) {
		const validSrc = `package p

import (
	"comptime"
	"reflect"
)

type Widget struct {
	A int
}

func name() (string, bool) {
	p := false
	const if comptime.IsPointer[*Widget]() {
		p = true
	}
	return reflect.TypeFor[Widget]().Name(), p
}
`
		const validWant = `package p

import (
	"comptime"
)

type Widget struct {
	A int
}

func name() (string, bool) {
	p := false
	const if comptime.IsPointer[*Widget]() {
		p = true
	}
	return comptime.TypeName[Widget](), p
}
`
		in := checkSrc(t, KindLgo, "existing_comptime.lgo", validSrc)
		results := Run(in)
		var got *Result
		for i := range results {
			if results[i].Rule == "perf::static_reflect" {
				got = &results[i]
				break
			}
		}
		if got == nil || len(got.Fixes) != 1 || len(got.Fixes[0].CompanionEdits()) != 1 {
			t.Fatalf("expected companion edit removing unused reflect import, got %+v", results)
		}
		rewritten := applyAtomicFix(t, validSrc, got.Pos, got.End, got.Fixes[0])
		if rewritten != validWant {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, validWant)
		}
		_ = checkSrc(t, KindLgo, "existing_comptime.lgo", rewritten)
	})

	t.Run("skips map literals, unspellable generic args, stranded locals, and generic receiver methods", func(t *testing.T) {
		const src = `package p

import "reflect"

func nextKey() int { return 1 }

type Box[T any] struct{ V T }

func (Box[T]) Name() string {
	return reflect.TypeFor[T]().Name()
}

var _ interface{ Name() string } = Box[int]{}

func skipEdgeCases(dyn any) (string, string, string, string) {
	only := 42
	return reflect.TypeOf(map[int]int{nextKey(): 0}).Name(),
		reflect.TypeOf(map[any]int{dyn: 1}).Name(),
		reflect.TypeFor[Box[struct{ x int }]]().String(),
		reflect.TypeOf(only).Name()
}
`
		in := checkSrc(t, KindLgo, "edgecases.lgo", src)
		for _, res := range Run(in) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("unexpected perf::static_reflect on unsafe rewrite candidate: %+v", res)
			}
		}
	})

	t.Run("keeps reflect import when dynamic reflection remains and preserves int typing", func(t *testing.T) {
		const src = `package p

import (
	"reflect"
)

type Box struct {
	X int64
}

func inspect(anyVal any, b Box) (int, string) {
	dyn := reflect.TypeOf(anyVal).String()
	return reflect.TypeOf(b).NumField(), dyn
}
`
		const want = `package p

import (
	"comptime"
	"reflect"
)

type Box struct {
	X int64
}

func inspect(anyVal any, b Box) (int, string) {
	dyn := reflect.TypeOf(anyVal).String()
	return int(comptime.NumField[Box]()), dyn
}
`
		in := checkSrc(t, KindLgo, "box.lgo", src)
		results := Run(in)
		var matches []Result
		for _, res := range results {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected exactly 1 static_reflect finding (dynamic anyVal skipped), got %+v", matches)
		}
		rewritten := applyAtomicFix(t, src, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if rewritten != want {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, want)
		}
		for _, rr := range Run(checkSrc(t, KindLgo, "box.lgo", rewritten)) {
			if rr.Rule == "perf::static_reflect" {
				t.Fatalf("rewritten source still triggered perf::static_reflect: %+v", rr)
			}
		}
	})

	t.Run("inactive on plain Go files and non-lint builds", func(t *testing.T) {
		const goSrc = `package p

import "reflect"

type S struct{ X int }

func f() string { return reflect.TypeFor[S]().Name() }
`
		inGo := checkSrc(t, KindGo, "s.go", goSrc)
		for _, res := range Run(inGo) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("perf::static_reflect fired on KindGo: %+v", res)
			}
		}
		inBuild := checkSrc(t, KindLgo, "s.lgo", goSrc)
		inBuild.LintCommand = false
		for _, res := range Run(inBuild) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("perf::static_reflect fired during non-lint build: %+v", res)
			}
		}
	})

	t.Run("skips numeric queries inside shifts and wrapping arithmetic while matching layout queries", func(t *testing.T) {
		const src = `package p

import (
	"math/bits"
	"reflect"
)

type One struct{ X int }

func calc[T any]() (uint, uintptr) {
	wrapped := uint(reflect.TypeFor[One]().NumField() << (bits.UintSize - 1))
	return wrapped, reflect.TypeFor[T]().Size()
}

func bitwise() (int, int) {
	const shift = bits.UintSize - 1
	return ((((reflect.TypeFor[One]().NumField() | 0) & 1) ^ 0) &^ 0) << shift,
		(3 &^ (0 ^ (1 & (0 | reflect.TypeFor[One]().NumField())))) << shift
}
`
		in := checkSrc(t, KindLgo, "wrap_and_layout.lgo", src)
		var matches []Result
		for _, res := range Run(in) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected only Size() in generic layout pos to match (wrapping shift skipped), got %+v", matches)
		}
		rewritten := applyAtomicFix(t, src, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if !strings.Contains(rewritten, "comptime.SizeOf[T]()") {
			t.Fatalf("rewritten source does not contain comptime.SizeOf[T]():\n%s", rewritten)
		}
		_ = checkSrc(t, KindLgo, "wrap_and_layout.lgo", rewritten)
	})

	t.Run("does not rewrite guarded field counts for unproven type parameters", func(t *testing.T) {
		const src = `package p

import "reflect"

type Record struct{ N int }

func countAny[A any]() int {
	if reflect.TypeFor[A]().Kind() != reflect.Struct {
		return 0
	}
	return reflect.TypeFor[A]().NumField()
}

var _ = countAny[int]()

func countMixed[M int|Record]() int {
	if reflect.TypeFor[M]().Kind() != reflect.Struct {
		return 0
	}
	return reflect.TypeFor[M]().NumField()
}

var _ = countMixed[int]()

func countStruct[S ~struct{ N int }]() int { return reflect.TypeFor[S]().NumField() }

var _ = countStruct[Record]()
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "guarded_field_counts.lgo", src)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected only proven struct field count to match, got %+v", matches)
		}
		rewritten := applyAtomicFix(t, src, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if !strings.Contains(rewritten, "comptime.NumField[S]()") {
			t.Fatalf("rewritten source does not contain comptime.NumField[S]():\n%s", rewritten)
		}
		_ = checkSrc(t, KindLgo, "guarded_field_counts.lgo", rewritten)
	})

	t.Run("field count on nested type argument", func(t *testing.T) {
		const src = `package p

import "reflect"

type Box[V any] struct{ Value V }

func count[V any]() (int, int) {
	return reflect.TypeFor[Box[V]]().NumField(), reflect.TypeFor[
		Box[Box[V]],
	]().NumField()
}

var _, _ = count[int]()
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "nested_type_argument.lgo", src)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 2 {
			t.Fatalf("expected exactly two static_reflect findings for nested type argument, got %+v", matches)
		}
		for _, match := range matches {
			if len(match.Fixes) != 1 {
				t.Fatalf("expected exactly one fix for static_reflect finding, got %+v", match)
			}
			rewritten := applyAtomicFix(t, src, match.Pos, match.End, match.Fixes[0])
			if !strings.Contains(rewritten, "comptime.NumField[") {
				t.Fatalf("rewritten source does not contain comptime.NumField fix:\n%s", rewritten)
			}
			_ = checkSrc(t, KindLgo, "nested_type_argument.lgo", rewritten)
		}
	})

	t.Run("rewrites multi-ref relational Implements query and swaps sole reflect import", func(t *testing.T) {
		const src = `package p

import "reflect"

type Runner interface{ Run() }

type Worker struct{ ID int }

func (Worker) Run() {}

func ok() bool {
	return reflect.PointerTo(reflect.TypeFor[Worker]()).Elem().Implements(reflect.TypeFor[Runner]())
}
`
		const want = `package p

import "comptime"

type Runner interface{ Run() }

type Worker struct{ ID int }

func (Worker) Run() {}

func ok() bool {
	return comptime.Implements[Worker, Runner]()
}
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "rel_impl.lgo", src)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected 1 relational perf::static_reflect autofix, got %+v", matches)
		}
		rewritten := applyAtomicFix(t, src, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if rewritten != want {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, want)
		}
		_ = checkSrc(t, KindLgo, "rel_impl.lgo", rewritten)
	})

	t.Run("rewrites Kind().String(), fixed-width Bits(), ValueOf.Type(), and generic/chan/func/unsafe types while skipping unproven Bits/Implements", func(t *testing.T) {
		const src = `package p

import (
	"reflect"
	"unsafe"
)

type Box[T any] struct{ V T }

func meta(b Box[int], ch chan (<-chan int), fn func(int) error, up unsafe.Pointer) (string, string, string, string, int) {
	return reflect.TypeOf(b).Kind().String(),
		reflect.TypeOf(ch).String(),
		reflect.TypeOf(fn).String(),
		reflect.TypeOf(up).Name(),
		reflect.ValueOf(int32(7)).Type().Bits()
}

func guarded[T, U any]() (int, bool) {
	if reflect.TypeFor[T]().Kind() != reflect.Int {
		return 0, false
	}
	if reflect.TypeFor[U]().Kind() != reflect.Interface {
		return reflect.TypeFor[T]().Bits(), false
	}
	return reflect.TypeFor[T]().Bits(), reflect.TypeFor[T]().Implements(reflect.TypeFor[U]())
}

var _, _ = guarded[int, any]()
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "expanded_lint.lgo", src)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 5 {
			t.Fatalf("expected 5 findings in meta() and 0 in guarded(), got %d: %+v", len(matches), matches)
		}
		for _, m := range matches {
			if len(m.Fixes) != 1 {
				t.Fatalf("expected autofix on %+v", m)
			}
			rewritten := applyAtomicFix(t, src, m.Pos, m.End, m.Fixes[0])
			_ = checkSrc(t, KindLgo, "expanded_lint.lgo", rewritten)
		}
	})

	t.Run("retains reflect import when autofix replacement type arguments still reference reflect", func(t *testing.T) {
		const srcSole = `package p

import "reflect"

func f() string {
	return reflect.TypeFor[reflect.Value]().Name()
}
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "keep_reflect_sole.lgo", srcSole)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected 1 autofix on keep_reflect_sole.lgo, got %+v", matches)
		}
		rewrittenSole := applyAtomicFix(t, srcSole, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if !strings.Contains(rewrittenSole, `"reflect"`) || !strings.Contains(rewrittenSole, `"comptime"`) {
			t.Fatalf("expected both reflect and comptime imports after autofix:\n%s", rewrittenSole)
		}
		_ = checkSrc(t, KindLgo, "keep_reflect_sole.lgo", rewrittenSole)

		const srcWithComptime = `package p

import (
	"comptime"
	"reflect"
)

const k = comptime.TypeName[int]()

func rel() (string, bool) {
	return reflect.PointerTo(reflect.TypeFor[reflect.Value]()).Elem().Kind().String(),
		reflect.TypeFor[reflect.Value]().AssignableTo(reflect.TypeFor[any]())
}
`
		matches = nil
		for _, res := range Run(checkSrc(t, KindLgo, "keep_reflect_with_ct.lgo", srcWithComptime)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 2 {
			t.Fatalf("expected 2 findings on keep_reflect_with_ct.lgo, got %+v", matches)
		}
		for _, m := range matches {
			if len(m.Fixes) != 1 {
				t.Fatalf("expected autofix on %+v", m)
			}
			rewritten := applyAtomicFix(t, srcWithComptime, m.Pos, m.End, m.Fixes[0])
			if !strings.Contains(rewritten, `"reflect"`) {
				t.Fatalf("expected reflect import to remain:\n%s", rewritten)
			}
			_ = checkSrc(t, KindLgo, "keep_reflect_with_ct.lgo", rewritten)
		}
	})

	t.Run("declines derived-type autofix that would strand another import while rewriting when retained", func(t *testing.T) {
		const srcStranded = `package p

import (
	"fmt"
	"reflect"
)

func f() string {
	return reflect.TypeFor[map[fmt.Stringer]int]().Elem().Name()
}
`
		for _, res := range Run(checkSrc(t, KindLgo, "stranded_other_imp.lgo", srcStranded)) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("expected derived-type rewrite stranding fmt import to be declined, got %+v", res)
			}
		}

		const srcRetained = `package p

import (
	"fmt"
	"reflect"
)

func f() string {
	return reflect.TypeFor[map[int]fmt.Stringer]().Elem().Name()
}
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "retained_other_imp.lgo", srcRetained)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected 1 autofix when fmt remains used in rewritten type, got %+v", matches)
		}
		rewritten := applyAtomicFix(t, srcRetained, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if !strings.Contains(rewritten, `comptime.TypeName[fmt.Stringer]()`) || !strings.Contains(rewritten, `"fmt"`) || strings.Contains(rewritten, `"reflect"`) {
			t.Fatalf("unexpected rewritten source:\n%s", rewritten)
		}
		_ = checkSrc(t, KindLgo, "retained_other_imp.lgo", rewritten)

		const srcStrandedReflectAlias = `package p

import (
	"reflect"
	r2 "reflect"
)

func f() string {
	return reflect.TypeFor[map[r2.Value]int]().Elem().Name()
}
`
		for _, res := range Run(checkSrc(t, KindLgo, "stranded_reflect_alias.lgo", srcStrandedReflectAlias)) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("expected derived-type rewrite stranding r2 reflect alias to be declined, got %+v", res)
			}
		}
	})

	t.Run("declines inaccessible foreign derived or expression types while rewriting exported foreign types and aliases", func(t *testing.T) {
		const foreignSrc = `package foreign

type hidden int
type Exported int
type PublicHiddenSlice []hidden
type PublicExportedSlice []Exported
type PublicAlias = hidden
type PublicAliasSlice []PublicAlias
type PublicIfaceSlice []interface{ secret() }

var HiddenVal hidden
`
		foreignMap := map[string]string{"example.com/foreign": foreignSrc}

		const srcHidden = `package p

import (
	"example.com/foreign"
	"reflect"
)

func f() (string, string, string) {
	return reflect.TypeFor[foreign.PublicHiddenSlice]().Elem().Name(),
		reflect.TypeOf(foreign.HiddenVal).Name(),
		reflect.TypeFor[foreign.PublicIfaceSlice]().Elem().String()
}
`
		for _, res := range Run(checkSrcWithForeign(t, "hidden_foreign.lgo", srcHidden, foreignMap)) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("expected inaccessible foreign derived/expr types to be declined, got %+v", res)
			}
		}

		const srcExported = `package p

import (
	"example.com/foreign"
	"reflect"
)

func f() string {
	return reflect.TypeFor[foreign.PublicExportedSlice]().Elem().Name()
}
`
		var matches []Result
		for _, res := range Run(checkSrcWithForeign(t, "exported_foreign.lgo", srcExported, foreignMap)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected 1 autofix on exported foreign element type, got %+v", matches)
		}
		rewritten := applyAtomicFix(t, srcExported, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if !strings.Contains(rewritten, `comptime.TypeName[foreign.Exported]()`) {
			t.Fatalf("missing comptime.TypeName[foreign.Exported]() in:\n%s", rewritten)
		}
		_ = checkSrcWithForeign(t, "exported_foreign.lgo", rewritten, foreignMap)

		const srcAlias = `package p

import (
	"example.com/foreign"
	"reflect"
)

func f() string {
	return reflect.TypeFor[foreign.PublicAliasSlice]().Elem().Name()
}
`
		matches = nil
		for _, res := range Run(checkSrcWithForeign(t, "alias_foreign.lgo", srcAlias, foreignMap)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 1 || len(matches[0].Fixes) != 1 {
			t.Fatalf("expected 1 autofix on exported foreign alias to hidden type, got %+v", matches)
		}
		rewrittenAlias := applyAtomicFix(t, srcAlias, matches[0].Pos, matches[0].End, matches[0].Fixes[0])
		if !strings.Contains(rewrittenAlias, `comptime.TypeName[foreign.PublicAlias]()`) {
			t.Fatalf("missing comptime.TypeName[foreign.PublicAlias]() in:\n%s", rewrittenAlias)
		}
		_ = checkSrcWithForeign(t, "alias_foreign.lgo", rewrittenAlias, foreignMap)
	})

	t.Run("declines constant-sensitive switch cases, map keys, and string index receivers", func(t *testing.T) {
		const srcBlocked = `package p

import "reflect"

type Pair struct {
	A int
	B int
}

func classify(s string, n int) int {
	switch s {
	case "int":
		return 1
	case reflect.TypeFor[int]().Kind().String():
		return 2
	case reflect.TypeFor[string]().Name():
		return 3
	}
	switch n {
	case 2:
		return 4
	case reflect.TypeFor[Pair]().NumField():
		return 5
	}
	m := map[string]int{
		"int": 1,
		reflect.TypeFor[int]().Kind().String(): 2,
	}
	if false {
		_ = reflect.TypeFor[int]().PkgPath()[0]
	}
	return len(m)
}
`
		for _, res := range Run(checkSrc(t, KindLgo, "const_sensitive.lgo", srcBlocked)) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("unexpected perf::static_reflect on constant-sensitive position: %+v", res)
			}
		}

		const srcAllowed = `package p

import "reflect"

func switchTagAndBody() string {
	switch reflect.TypeFor[int]().Kind().String() {
	case "int":
		return reflect.TypeFor[int]().Name()
	default:
		return ""
	}
}
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "switch_tag.lgo", srcAllowed)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 2 {
			t.Fatalf("expected 2 diagnostics on switch tag and case body, got %+v", matches)
		}
	})

	t.Run("preserves array evaluation inside len and cap while reporting slice and func-lit len", func(t *testing.T) {
		const srcBlocked = `package p

import "reflect"

type Pair struct {
	A int
	B int
}

type NamedArr [2]string
type NamedArrPtr *NamedArr

func evalBounds(a []string, b []int) int {
	n := 0
	n += len([2]string{reflect.TypeFor[int]().Kind().String(), a[0]})
	n += cap(&[2]string{reflect.TypeFor[int]().Name(), a[0]})
	n += len(NamedArr{reflect.TypeFor[string]().PkgPath(), a[0]})
	n += cap(NamedArrPtr(&NamedArr{reflect.TypeFor[Pair]().String(), a[0]}))
	n += len([2]int{reflect.TypeFor[Pair]().NumField(), b[0]})
	if false {
		_ = make([]int, reflect.TypeFor[Pair]().NumField(), 1)
	}
	return n
}
`
		for _, res := range Run(checkSrc(t, KindLgo, "len_array_blocked.lgo", srcBlocked)) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("unexpected perf::static_reflect on array len/cap operand: %+v", res)
			}
		}

		const srcAllowed = `package p

import "reflect"

type Pair struct {
	A int
	B int
}

func evalAllowed(a []string) int {
	n := len([]string{reflect.TypeFor[int]().Name(), a[0]})
	n += len([1]func() string{func() string { return reflect.TypeFor[Pair]().Name() }})
	return n
}
`
		var matches []Result
		for _, res := range Run(checkSrc(t, KindLgo, "len_slice_allowed.lgo", srcAllowed)) {
			if res.Rule == "perf::static_reflect" {
				matches = append(matches, res)
			}
		}
		if len(matches) != 2 {
			t.Fatalf("expected 2 diagnostics on slice and func-lit len operands, got %+v", matches)
		}
		for _, m := range matches {
			if len(m.Fixes) != 1 {
				t.Fatalf("expected autofix on %+v", m)
			}
			rewritten := applyAtomicFix(t, srcAllowed, m.Pos, m.End, m.Fixes[0])
			_ = checkSrc(t, KindLgo, "len_slice_allowed.lgo", rewritten)
		}
	})
}

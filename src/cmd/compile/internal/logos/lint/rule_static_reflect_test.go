// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"internal/testenv"
	"testing"
)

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
		const src = `package p

import (
	"comptime"
	"reflect"
)

type Widget struct {
	A int
}

const hasPtr = comptime.IsPointer[*Widget]()

func name() string {
	return reflect.TypeFor[Widget]().Name()
}
`
		const want = `package p

import (
	"comptime"
)

type Widget struct {
	A int
}

const hasPtr = comptime.IsPointer[*Widget]()

func name() string {
	return comptime.TypeName[Widget]()
}
`
		// Use a const if so the source typechecks under LoGOs comptime rules.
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
		_ = src
		_ = want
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
		// Ensure the rewritten source compiles cleanly with no unused import error.
		_ = checkSrc(t, KindLgo, "existing_comptime.lgo", rewritten)
	})

	t.Run("skips map literals with key side effects or interface keys", func(t *testing.T) {
		const src = `package p

import "reflect"

func nextKey() int { return 1 }

func skipSideEffects(dyn any) (string, string) {
	return reflect.TypeOf(map[int]int{nextKey(): 0}).Name(),
		reflect.TypeOf(map[any]int{dyn: 1}).Name()
}
`
		in := checkSrc(t, KindLgo, "mapkeys.lgo", src)
		for _, res := range Run(in) {
			if res.Rule == "perf::static_reflect" {
				t.Fatalf("unexpected perf::static_reflect on side-effecting/panicking map literal: %+v", res)
			}
		}
	})

	t.Run("keeps reflect import when dynamic reflection remains", func(t *testing.T) {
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
	return comptime.NumField[Box](), dyn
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
}

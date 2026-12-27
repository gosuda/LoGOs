// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lint

import (
	"internal/testenv"
	"testing"
)

func runStaticReflectRule(in *Input) []Diagnostic {
	var diags []Diagnostic
	p := &Pass{
		Pkg:    in.Pkg,
		Info:   in.Info,
		Files:  in.Files,
		Kind:   in.Kind,
		Policy: in.Policy,
		in:     in,
		report: func(d Diagnostic) {
			diags = append(diags, d)
		},
	}
	staticReflect.Check(p)
	return diags
}

func TestStaticReflectRuleAndAutofix(t *testing.T) {
	testenv.MustHaveGoBuild(t)

	if staticReflect.ID != "perf::static_reflect" || staticReflect.Go || !staticReflect.LintOnly || staticReflect.Group != Perf {
		t.Fatalf("unexpected staticReflect rule definition: %+v", staticReflect)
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
		diags := runStaticReflectRule(in)
		if len(diags) != 1 || len(diags[0].Fixes) != 1 || len(diags[0].Fixes[0].CompanionEdits()) != 1 {
			t.Fatalf("expected perf::static_reflect autofix with companion import edit, got %+v", diags)
		}
		rewritten := applyAtomicFix(t, src, diags[0].Pos, diags[0].End, diags[0].Fixes[0])
		if rewritten != want {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, want)
		}
		if rr := runStaticReflectRule(checkSrc(t, KindLgo, "widget.lgo", rewritten)); len(rr) != 0 {
			t.Fatalf("rewritten source still triggered perf::static_reflect: %+v", rr)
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
		diags := runStaticReflectRule(in)
		if len(diags) != 1 || len(diags[0].Fixes) != 1 {
			t.Fatalf("expected exactly 1 static_reflect finding (dynamic anyVal skipped), got %+v", diags)
		}
		rewritten := applyAtomicFix(t, src, diags[0].Pos, diags[0].End, diags[0].Fixes[0])
		if rewritten != want {
			t.Fatalf("rewritten:\n%s\nwant:\n%s", rewritten, want)
		}
		if rr := runStaticReflectRule(checkSrc(t, KindLgo, "box.lgo", rewritten)); len(rr) != 0 {
			t.Fatalf("rewritten source still triggered perf::static_reflect: %+v", rr)
		}
	})

	t.Run("inactive on plain Go files", func(t *testing.T) {
		const goSrc = `package p

import "reflect"

type S struct{ X int }

func f() string { return reflect.TypeFor[S]().Name() }
`
		inGo := checkSrc(t, KindGo, "s.go", goSrc)
		if diags := runStaticReflectRule(inGo); len(diags) != 0 {
			t.Fatalf("perf::static_reflect fired on KindGo: %+v", diags)
		}
	})
}

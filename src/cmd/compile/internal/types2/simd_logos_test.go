// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2_test

import (
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestLogosSIMDWordLanes(t *testing.T) {
	for _, arch := range []string{"386", "amd64"} {
		for _, word := range []string{"int", "uint", "uintptr"} {
			t.Run(arch+"/"+word, func(t *testing.T) {
				checkSIMDWordLanes(t, arch, word)
			})
		}
	}
}

func checkSIMDWordLanes(t *testing.T, arch, word string) {
	conf := types2.Config{Logos: true, Sizes: types2.SizesFor("gc", arch)}
	for _, expr := range []string{"a + a", "a.sum()"} {
		if err := checkSIMDExpr(t, &conf, "[8]"+word, expr); err != nil {
			t.Errorf("%s %s: %v", "[8]"+word, expr, err)
		}
		typ := "[16]" + word
		err := checkSIMDExpr(t, &conf, typ, expr)
		if err == nil || !strings.Contains(err.Error(), "[correctness::simd_array_too_large] "+typ+" is 128 bytes") {
			t.Errorf("%s %s: want 128-byte SIMD size error, got %v", typ, expr, err)
		}
	}
}

func TestLogosSIMDSizeBounds(t *testing.T) {
	conf := types2.Config{Logos: true, Sizes: types2.SizesFor("gc", "amd64")}
	for _, expr := range []string{"a + a", "a.sum()"} {
		for _, typ := range []string{"[64]uint8", "[32]int16", "[16]float32", "[8]uint64"} {
			if err := checkSIMDExpr(t, &conf, typ, expr); err != nil {
				t.Errorf("%s %s: %v", typ, expr, err)
			}
		}
		for _, typ := range []string{"[128]uint8", "[64]int16", "[32]float32", "[16]uint64"} {
			err := checkSIMDExpr(t, &conf, typ, expr)
			if err == nil || !strings.Contains(err.Error(), "[correctness::simd_array_too_large] "+typ+" is 128 bytes") {
				t.Errorf("%s %s: want 128-byte SIMD size error, got %v", typ, expr, err)
			}
		}
		if err := checkSIMDExpr(t, &conf, "[7]uint64", expr); err == nil || !strings.Contains(err.Error(), "[correctness::simd_array_shape]") {
			t.Errorf("[7]uint64 %s: want SIMD shape error, got %v", expr, err)
		}
	}
}

func TestLogosSIMDSizeOverflow(t *testing.T) {
	width := regexp.MustCompile(`\b8\b`)
	for _, expr := range []string{"a + a", "a.sum()"} {
		src := "package p; func f() { _ = " + expr + " }"
		// Inject the type directly so array-bound checking cannot mask the SIMD diagnostic.
		for _, n := range []int64{1 << 60, 1 << 61} {
			file, err := syntax.Parse(syntax.NewFileBase("overflow.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
			if err != nil {
				t.Fatal(err)
			}
			pkg := types2.NewPackage("p", "p")
			typ := types2.NewArray(types2.Typ[types2.Uint64], n)
			pkg.Scope().Insert(types2.NewVar(syntax.Pos{}, pkg, "a", typ))
			conf := types2.Config{Logos: true}
			err = types2.NewChecker(&conf, pkg, nil).Files([]*syntax.File{file})
			if err == nil || !strings.Contains(err.Error(), "[correctness::simd_array_too_large]") ||
				!strings.Contains(err.Error(), strconv.FormatInt(n, 10)) || !width.MatchString(err.Error()) ||
				strings.Contains(err.Error(), " is 0 bytes") || strings.Contains(err.Error(), "-9223372036854775808") {
				t.Errorf("%s %s: want SIMD size error with %d lanes of width 8, got %v", typ, expr, n, err)
			}
		}
	}
}

func checkSIMDExpr(t *testing.T, conf *types2.Config, typ, expr string) error {
	src := "package p; func f(a " + typ + ") { _ = " + expr + " }"
	file, err := syntax.Parse(syntax.NewFileBase("word.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conf.Check("p", []*syntax.File{file}, nil)
	return err
}

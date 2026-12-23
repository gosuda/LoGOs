// Copyright 2026 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package types2_test

import (
	"cmd/compile/internal/syntax"
	"cmd/compile/internal/types2"
	"fmt"
	"math"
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
		for _, n := range []int64{1 << 60, 1 << 61} {
			typ := types2.NewArray(types2.Typ[types2.Uint64], n)
			err := checkSIMDInjected(t, &types2.Config{Logos: true}, typ, expr)
			if err == nil || !strings.Contains(err.Error(), "[correctness::simd_array_too_large]") ||
				!strings.Contains(err.Error(), strconv.FormatInt(n, 10)) || !width.MatchString(err.Error()) ||
				strings.Contains(err.Error(), " is 0 bytes") || strings.Contains(err.Error(), "-9223372036854775808") {
				t.Errorf("%s %s: want SIMD size error with %d lanes of width 8, got %v", typ, expr, n, err)
			}
		}
	}
}

func TestLogosSIMDSizeOverflowBoundary(t *testing.T) {
	lanes := []struct {
		kind  types2.BasicKind
		width int64
	}{
		{types2.Uint8, 1},
		{types2.Int16, 2},
		{types2.Uint32, 4},
		{types2.Float32, 4},
		{types2.Float64, 8},
		{types2.Int, 8},
		{types2.Uint, 8},
		{types2.Uintptr, 8},
	}
	for _, arch := range []string{"386", "amd64"} {
		conf := types2.Config{Logos: true, Sizes: types2.SizesFor("gc", arch)}
		for _, lane := range lanes {
			elem := types2.Typ[lane.kind]
			fits := int64(math.MaxInt64) / lane.width
			for _, expr := range []string{"a + a", "a.sum()"} {
				want := fmt.Sprintf("[correctness::simd_array_too_large] [%d]%s is %d bytes; ", fits, elem, fits*lane.width)
				err := checkSIMDInjected(t, &conf, types2.NewArray(elem, fits), expr)
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s [%d]%s %s: want %q, got %v", arch, fits, elem, expr, want, err)
				}
				if lane.width == 1 {
					continue
				}
				n := fits + 1
				want = fmt.Sprintf("[correctness::simd_array_too_large] [%d]%s has %d lanes of width %d bytes; ", n, elem, n, lane.width)
				err = checkSIMDInjected(t, &conf, types2.NewArray(elem, n), expr)
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Errorf("%s [%d]%s %s: want %q, got %v", arch, n, elem, expr, want, err)
				}
			}
		}
	}
}

// Inject the type directly so array-bound checking cannot mask the SIMD diagnostic.
func checkSIMDInjected(t *testing.T, conf *types2.Config, typ types2.Type, expr string) error {
	src := "package p; func f() { _ = " + expr + " }"
	file, err := syntax.Parse(syntax.NewFileBase("overflow.lgo"), strings.NewReader(src), nil, nil, syntax.LogosMode)
	if err != nil {
		t.Fatal(err)
	}
	pkg := types2.NewPackage("p", "p")
	pkg.Scope().Insert(types2.NewVar(syntax.Pos{}, pkg, "a", typ))
	return types2.NewChecker(conf, pkg, nil).Files([]*syntax.File{file})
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
